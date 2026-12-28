package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/store"
)

const (
	// maxStreams bounds the event streams open at once.
	maxStreams = 16
	// PollInterval is how often a stream reads its task and transcript.
	PollInterval = 2 * time.Second
	// KeepaliveInterval is the longest a stream stays silent: a comment
	// keeps proxies from closing an idle one.
	KeepaliveInterval = 14 * time.Second
	// TokenRecheckInterval is how often a stream an API token opened
	// checks again that the token holds (not revoked, not expired): each
	// check reads the token's row, so not at every poll.
	TokenRecheckInterval = 20 * time.Second
	// StreamLifetime is how long a stream lasts before the server closes
	// it; the browser's EventSource reconnects from its last entry id.
	StreamLifetime = 30 * time.Minute
	// RetryMillis is the reconnection delay the stream asks for.
	RetryMillis = 3000
	// streamPage is the most entries one transcript read returns.
	streamPage = 200
	// streamReadTimeout and streamWriteTimeout bound one poll's reads and
	// one event's write.
	streamReadTimeout  = 5 * time.Second
	streamWriteTimeout = 10 * time.Second
)

// Stream events, the event field of each.
const (
	EventTask      = "task"
	EventEntry     = "entry"
	EventRun       = "run"
	EventRunEvent  = "run-event"
	EventDraft     = "draft"
	EventPlan      = "plan"
	EventReconnect = "reconnect"
	EventGone      = "gone"
)

// Stream refusals.
const (
	ErrBadTaskID = "task id must be a positive integer"
	ErrBadAfter  = "after must be an event id the stream sent"
	ErrNoTask    = "no such task"
)

// ticker is what paces a stream.
type ticker interface {
	C() <-chan time.Time
	Stop()
}

type timeTicker struct{ *time.Ticker }

func (t timeTicker) C() <-chan time.Time { return t.Ticker.C }

func realTicker(d time.Duration) ticker { return timeTicker{time.NewTicker(d)} }

// Ticks a stream counts for each interval.
var (
	keepaliveTicks = int(KeepaliveInterval / PollInterval)
	lifetimeTicks  = int(StreamLifetime / PollInterval)
	// tokenTicks are the polls between a task stream's token checks.
	tokenTicks = int(TokenRecheckInterval / PollInterval)
)

// taskEvents serves PathTaskEvents: GET, a text/event-stream of the
// task's summary (event task, again whenever a field changes), of its
// transcript entries (event entry) and of its followed runs' stored
// output (event run for a stream's header, again whenever it changes;
// event run-event for each event) and of its asks' reply drafts (event
// draft, again whenever its body changes; no id) and of its plan and
// planning (event plan, again whenever either changes; not at first for
// a task with neither; no id), resumed from the cursor of
// Last-Event-ID or ?after (each entry and run event's id), until the
// client goes, StreamLifetime passes or the API shuts down (both after
// event reconnect without an id: a planned close the page does not
// report), the database fails, or the task disappears (event gone).
func (a *API) taskEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
		return
	}
	id, at, msg := streamQuery(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !a.acquireStream(w, RouteTaskEvents) {
		return
	}
	defer a.releaseStream()
	s := &stream{api: a, w: w, rc: http.NewResponseController(w), id: id, after: at.entry, runs: at.runs}
	task, err := s.readTask(r.Context())
	switch {
	case errors.Is(err, store.ErrNoTask):
		writeError(w, http.StatusNotFound, ErrNoTask)
		return
	case err != nil:
		a.cfg.Log.Warn("event stream read failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
		return
	}
	s.run(r.Context(), task)
}

// streamQuery reads the task id and the cursor to resume from:
// Last-Event-ID (a reconnection) over ?after, the start without either;
// msg names the first bad one.
func streamQuery(r *http.Request) (id int64, at cursor, msg string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, cursor{}, ErrBadTaskID
	}
	s := r.Header.Get("Last-Event-ID")
	if s == "" {
		s = r.URL.Query().Get("after")
	}
	at, ok := parseCursor(s)
	if !ok {
		return 0, cursor{}, ErrBadAfter
	}
	return id, at, ""
}

// stream is one open event stream.
type stream struct {
	api   *API
	w     http.ResponseWriter
	rc    *http.ResponseController
	id    int64
	after int64
	// task is the JSON of the task summary last sent.
	task []byte
	// key is the task's Gordon id, which its runs name.
	key int64
	// runs are the followed run streams' positions, by Task UID.
	runs map[string]int64
	// headers are the JSON of each followed stream's header last sent.
	headers map[string][]byte
	// drafts are the ask drafts' bodies last sent, by key.
	drafts map[string]string
	// plan is the JSON of the plan stamp last sent (or read first).
	plan []byte
	// unchecked counts the polls since the token was last checked.
	unchecked int
}

// run writes the stream's events until it ends.
func (s *stream) run(ctx context.Context, task graph.TaskSummary) {
	if !s.open(ctx, task) {
		return
	}
	t := s.api.newTicker(PollInterval)
	defer t.Stop()
	for idle, ticks := 0, 0; ticks < lifetimeTicks; ticks++ {
		select {
		case <-ctx.Done():
			return
		case <-s.api.done:
			s.send(EventReconnect, "", struct{}{}) //nolint:errcheck // closing anyway
			return
		case <-t.C():
		}
		sent, err := s.poll(ctx)
		if err != nil {
			s.end(err)
			return
		}
		idle++
		if sent {
			idle = 0
		}
		if idle >= keepaliveTicks {
			if s.write(": keepalive\n\n") != nil {
				return
			}
			idle = 0
		}
	}
	s.send(EventReconnect, "", struct{}{}) //nolint:errcheck // closing anyway
}

// open writes the stream's headers and its first events: the task, its
// entries, the followed runs' output, the ask drafts and the plan; false when the
// stream ended.
func (s *stream) open(ctx context.Context, task graph.TaskSummary) bool {
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	if s.write(fmt.Sprintf("retry: %d\n\n", RetryMillis)) != nil {
		return false
	}
	if _, err := s.sendTask(task); err != nil {
		return false
	}
	if _, err := s.entries(ctx); err != nil {
		s.end(err)
		return false
	}
	if _, err := s.followRuns(ctx); err != nil {
		s.end(err)
		return false
	}
	if _, err := s.sendDrafts(ctx); err != nil {
		s.end(err)
		return false
	}
	if _, err := s.sendPlan(ctx); err != nil {
		s.end(err)
		return false
	}
	return true
}

// poll sends the task if it changed, the entries recorded since the
// last, the followed runs' output, the ask drafts and the plan that
// changed; sent reports whether it wrote anything. A stream opened with
// an API token first checks, every tokenTicks polls, that the token
// still holds (errTokenEnded once it is revoked or expired).
func (s *stream) poll(ctx context.Context) (sent bool, err error) {
	if s.unchecked++; s.unchecked >= tokenTicks {
		s.unchecked = 0
		if err := s.authorized(ctx); err != nil {
			return false, err
		}
	}
	task, err := s.readTask(ctx)
	if err != nil {
		return false, err
	}
	if sent, err = s.sendTask(task); err != nil {
		return false, err
	}
	n, err := s.entries(ctx)
	if err != nil {
		return false, err
	}
	m, err := s.followRuns(ctx)
	if err != nil {
		return false, err
	}
	k, err := s.sendDrafts(ctx)
	if err != nil {
		return false, err
	}
	p, err := s.sendPlan(ctx)
	return sent || n > 0 || m > 0 || k > 0 || p > 0, err
}

// sendTask sends task unless it is the one last sent; sent reports
// whether it did.
func (s *stream) sendTask(task graph.TaskSummary) (sent bool, err error) {
	b, err := json.Marshal(task)
	if err != nil {
		return false, err
	}
	if string(b) == string(s.task) {
		return false, nil
	}
	if err := s.write("event: " + EventTask + "\ndata: " + string(b) + "\n\n"); err != nil {
		return false, err
	}
	s.task = b
	return true, nil
}

// authorized checks the stream's token again, within streamReadTimeout.
func (s *stream) authorized(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	return stillAuthorized(ctx)
}

// readTask reads the stream's task as the schema's summary.
func (s *stream) readTask(ctx context.Context) (graph.TaskSummary, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	v, err := s.api.cfg.Store.TaskView(ctx, s.id)
	if err != nil {
		return graph.TaskSummary{}, err
	}
	s.key = v.Row.ID
	return graph.Summary(v)
}

// entries sends every entry recorded after the last sent, a page at a
// time, and returns how many.
func (s *stream) entries(ctx context.Context) (int, error) {
	total := 0
	for {
		records, err := s.readEntries(ctx)
		if err != nil {
			return total, err
		}
		for _, e := range records {
			s.after = e.ID
			if err := s.send(EventEntry, s.cursor().String(), graph.Entry(e)); err != nil {
				return total, err
			}
			total++
		}
		if len(records) < streamPage {
			return total, nil
		}
	}
}

func (s *stream) readEntries(ctx context.Context) ([]store.TranscriptRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	return s.api.cfg.Store.TaskTranscript(ctx, s.id, s.after, streamPage)
}

// end closes the stream after err: a task gone gets event gone (the
// client should stop reconnecting); a token that no longer holds ends
// it silently (the reconnection is refused); a read failure is logged,
// and the client reconnects.
func (s *stream) end(err error) {
	if errors.Is(err, store.ErrNoTask) {
		s.send(EventGone, "", errorBody{Error: ErrNoTask}) //nolint:errcheck // closing anyway
		return
	}
	if errors.Is(err, errWrite) {
		return
	}
	if errors.Is(err, errTokenEnded) {
		s.api.cfg.Log.Info("event stream ended: its API token no longer holds", "task", s.id)
		return
	}
	s.api.cfg.Log.Warn("event stream read failed", "error", err)
}

// errWrite marks a failed write: the client went away.
var errWrite = errors.New("event stream write failed")

// send writes one event with data as its JSON, id when not "".
func (s *stream) send(event, id string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	msg := "event: " + event + "\ndata: " + string(b) + "\n\n"
	if id != "" {
		msg = "id: " + id + "\n" + msg
	}
	return s.write(msg)
}

// write writes msg and flushes it, within streamWriteTimeout (the
// server's write timeout would otherwise end a long stream).
func (s *stream) write(msg string) error {
	s.rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout)) //nolint:errcheck // not every writer supports it
	if _, err := s.w.Write([]byte(msg)); err != nil {
		return errWrite
	}
	if err := s.rc.Flush(); err != nil {
		return errWrite
	}
	return nil
}
