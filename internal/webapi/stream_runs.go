package webapi

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/store"
)

// A task stream follows the stored output (M2.2's run streams) of the
// task's runs that are still followed upstream: each stream's header
// (event run) and its events (event run-event) as the worker stores
// them. Every entry and run event's id is the stream's cursor after it,
// "<entry>" alone or "<entry>,<task uid>:<position>..." (both URL-safe: a query refuses ";") while it follows
// runs, so a reconnection resumes both exactly.

const (
	// MaxFollowedRuns bounds the runs one task stream follows at once.
	MaxFollowedRuns = 8
	// runEventPage is the most run events one read returns.
	runEventPage = 500
	// cursorSeparator and positionSeparator split a cursor.
	cursorSeparator   = ","
	positionSeparator = ":"
)

// taskUIDPattern is a Kubernetes UID as run_streams accepts it.
var taskUIDPattern = regexp.MustCompile(`^[0-9a-f-]{1,64}$`)

// cursor is where a stream stands: the last entry sent and, by Task UID,
// the position of the last event sent of each followed run (0 before
// its first).
type cursor struct {
	entry int64
	runs  map[string]int64
}

// parseCursor reads a cursor: "" is the start; ok is false for anything
// a stream would not have sent (an entry of 0 without a run, a position
// below 0, a bad or repeated Task UID, more than MaxFollowedRuns runs).
func parseCursor(s string) (c cursor, ok bool) {
	c.runs = map[string]int64{}
	if s == "" {
		return c, true
	}
	parts := strings.Split(s, cursorSeparator)
	if len(parts)-1 > MaxFollowedRuns {
		return cursor{}, false
	}
	entry, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || entry < 0 || (entry == 0 && len(parts) == 1) {
		return cursor{}, false
	}
	c.entry = entry
	for _, p := range parts[1:] {
		uid, pos, found := strings.Cut(p, positionSeparator)
		n, err := strconv.ParseInt(pos, 10, 64)
		if _, dup := c.runs[uid]; !found || err != nil || n < 0 || dup || !taskUIDPattern.MatchString(uid) {
			return cursor{}, false
		}
		c.runs[uid] = n
	}
	return c, true
}

// String is the cursor as an event id, its runs by Task UID.
func (c cursor) String() string {
	var b strings.Builder
	b.WriteString(strconv.FormatInt(c.entry, 10))
	uids := make([]string, 0, len(c.runs))
	for uid := range c.runs {
		uids = append(uids, uid)
	}
	slices.Sort(uids)
	for _, uid := range uids {
		b.WriteString(cursorSeparator + uid + positionSeparator + strconv.FormatInt(c.runs[uid], 10))
	}
	return b.String()
}

// cursor is where s stands.
func (s *stream) cursor() cursor {
	return cursor{entry: s.after, runs: s.runs}
}

// runEventData is a run-event's data: the event as Lucarne sent it.
type runEventData struct {
	TaskUID string          `json:"taskUid"`
	Pos     graph.ID        `json:"pos"`
	Event   json.RawMessage `json:"event"`
}

// followRuns sends what the followed runs stored since the last poll and
// returns how many events (headers included) it wrote. It follows the runs the cursor names
// and those still followed upstream (newest first, up to
// MaxFollowedRuns), and stops following a run once it has sent its end
// and its last event.
func (s *stream) followRuns(ctx context.Context) (int, error) {
	streams, err := s.readStreams(ctx)
	if err != nil {
		return 0, err
	}
	followed := s.pick(streams)
	total := 0
	for _, v := range followed {
		n, err := s.followRun(ctx, v)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (s *stream) readStreams(ctx context.Context) ([]store.RunStreamView, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	return s.api.cfg.Store.TaskRunStreams(ctx, s.vikunjaID, graph.MaxTaskRunStreams)
}

// pick returns the streams to follow, oldest first, and forgets the
// followed runs no longer listed.
func (s *stream) pick(streams []store.RunStreamView) []store.RunStreamView {
	listed := map[string]bool{}
	var out []store.RunStreamView
	for i := len(streams) - 1; i >= 0; i-- {
		v := streams[i]
		listed[v.TaskUID] = true
		_, known := s.runs[v.TaskUID]
		if known || (v.Ended == "" && len(s.runs) < MaxFollowedRuns) {
			s.runs[v.TaskUID] = s.runs[v.TaskUID]
			out = append(out, v)
		}
	}
	for uid := range s.runs {
		if !listed[uid] {
			s.forget(uid)
		}
	}
	slices.Reverse(out)
	return out
}

// forget stops following run uid.
func (s *stream) forget(uid string) {
	delete(s.runs, uid)
	delete(s.headers, uid)
}

// followRun sends v's header if it changed, then its events after the
// last sent, a page at a time; once v has ended and nothing is left, it
// forgets v.
func (s *stream) followRun(ctx context.Context, v store.RunStreamView) (int, error) {
	sent, err := s.sendHeader(v)
	if err != nil {
		return 0, err
	}
	total := 0
	if sent {
		total++
	}
	for {
		events, err := s.readRunEvents(ctx, v.TaskUID)
		if err != nil {
			return total, err
		}
		for _, e := range events {
			s.runs[v.TaskUID] = e.Pos
			data := runEventData{TaskUID: v.TaskUID, Pos: graph.ID(e.Pos), Event: e.Body}
			if err := s.send(EventRunEvent, s.cursor().String(), data); err != nil {
				return total, err
			}
			total++
		}
		if len(events) < runEventPage {
			break
		}
	}
	if v.Ended != "" {
		s.forget(v.TaskUID)
	}
	return total, nil
}

func (s *stream) readRunEvents(ctx context.Context, uid string) ([]store.StoredRunEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	return s.api.cfg.Store.RunEvents(ctx, uid, s.runs[uid], runEventPage)
}

// sendHeader sends v's header unless it is the one last sent; sent
// reports whether it did.
func (s *stream) sendHeader(v store.RunStreamView) (sent bool, err error) {
	b, err := json.Marshal(graph.Stream(v))
	if err != nil {
		return false, err
	}
	if string(b) == string(s.headers[v.TaskUID]) {
		return false, nil
	}
	if err := s.write("event: " + EventRun + "\ndata: " + string(b) + "\n\n"); err != nil {
		return false, err
	}
	if s.headers == nil {
		s.headers = map[string][]byte{}
	}
	s.headers[v.TaskUID] = b
	return true, nil
}
