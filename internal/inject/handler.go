package inject

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// Path is the message route, on the agent listener: a live run's pod
// asks for the messages delivered into it by its Task's name and
// generation (its kelos.dev/task and gordon.spe.quebec/inbox labels).
const Path = "/v2/runs/{name}/{inbox}/messages"

// AfterParam is the query parameter naming the last delivery the run
// read: only later ones are answered.
const AfterParam = "after"

const (
	// maxRequests bounds the message requests in flight; more answer
	// 503. A delivery may wait for the admission lock.
	maxRequests = 8
	// maxRequestsPerTask bounds one task's message requests in flight,
	// so one token cannot take every slot from the other tasks.
	maxRequestsPerTask = 1
	// RequestTimeout bounds one request, the admission lock's wait
	// included: it fits in the agent listener's write timeout.
	RequestTimeout = 20 * time.Second
)

// Refusals, the text of their body.
const (
	errOrigin   = "requests from a browser origin are refused"
	errAuth     = "a task token is required: Authorization: Bearer <token>"
	errBusy     = "busy"
	errName     = "name must be a Kelos Task name"
	errInbox    = "inbox must be the run's generation, its gordon.spe.quebec/inbox pod label"
	errAfter    = "after must be a delivery id, a non-negative integer"
	errNotLive  = "not a live run of this task"
	errInternal = "internal error"
)

// Results, the fixed label set of Observer.
const (
	ResultOK          = "ok"
	ResultInvalid     = "invalid"
	ResultRefused     = "refused"
	ResultNotFound    = "not_found"
	ResultUnavailable = "unavailable"
)

// Results are the label values Observer reports.
var Results = []string{ResultOK, ResultInvalid, ResultRefused, ResultNotFound, ResultUnavailable}

// namePattern is the shape of a Kelos Task name (a DNS subdomain, at
// most run.MaxNameLength long to fit its kelos.dev/task label).
var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// Verifier returns the task a token was minted for (mcp.Keyring).
type Verifier interface {
	Verify(token string) (int64, error)
}

// Source is what the handler answers from (Deliverer).
type Source interface {
	Messages(ctx context.Context, task int64, name string, inboxID, after int64) ([]store.InjectedMessage, error)
}

// Observer records one request's result (Results).
type Observer func(result string)

// Handler serves the message route.
type Handler struct {
	tokens  Verifier
	source  Source
	observe Observer
	log     *slog.Logger
	slots   chan struct{}
	// mu guards inFlight, the requests in flight by task.
	mu       sync.Mutex
	inFlight map[int64]int
}

// New returns the handler verifying tokens with tokens and answering
// from source. observe may be nil.
func New(tokens Verifier, source Source, observe Observer, log *slog.Logger) *Handler {
	if observe == nil {
		observe = func(string) {}
	}
	return &Handler{tokens: tokens, source: source, observe: observe, log: log,
		slots: make(chan struct{}, maxRequests), inFlight: map[int64]int{}}
}

// Register routes Path on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST "+Path, func(w http.ResponseWriter, r *http.Request) {
		h.observe(h.serve(w, r))
	})
}

// Message is one delivered message as the route answers it.
type Message struct {
	ID int64 `json:"id"`
	// Run is the queued follow-up run the message no longer starts.
	Run string `json:"run"`
	// Source says the body's format: vikunja (imported HTML), gordon or github
	// (Markdown).
	Source      string    `json:"source"`
	Ref         string    `json:"ref"`
	Body        string    `json:"body"`
	DeliveredAt time.Time `json:"delivered_at"`
}

// answer is the route's answer.
type answer struct {
	Messages []Message `json:"messages"`
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) string {
	// A browser page could reach the listener through DNS rebinding: it
	// sends an Origin, an agent's client does not.
	if r.Header.Get("Origin") != "" {
		http.Error(w, errOrigin, http.StatusForbidden)
		return ResultRefused
	}
	task, ok := h.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-messages"`)
		http.Error(w, errAuth, http.StatusUnauthorized)
		return ResultRefused
	}
	name, inbox, after, problem := address(r)
	if problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return ResultInvalid
	}
	if !h.acquire(task) {
		http.Error(w, errBusy, http.StatusServiceUnavailable)
		return ResultUnavailable
	}
	defer h.release(task)
	ctx, cancel := context.WithTimeout(r.Context(), RequestTimeout)
	defer cancel()
	msgs, err := h.source.Messages(ctx, task, name, inbox, after)
	if errors.Is(err, store.ErrNotLiveRun) {
		http.Error(w, errNotLive, http.StatusNotFound)
		return ResultNotFound
	}
	if err != nil {
		h.log.Error("deliver messages", "task", task, "run", name, "inbox", inbox, "error", err)
		http.Error(w, errInternal, http.StatusInternalServerError)
		return ResultUnavailable
	}
	writeJSON(w, answerOf(msgs))
	return ResultOK
}

// address reads the request's run name, generation and after, or the
// refusal of the first that is malformed.
func address(r *http.Request) (name string, inbox, after int64, problem string) {
	name = r.PathValue("name")
	if len(name) > run.MaxNameLength || !namePattern.MatchString(name) {
		return "", 0, 0, errName
	}
	inbox, err := strconv.ParseInt(r.PathValue("inbox"), 10, 64)
	if err != nil || inbox <= 0 {
		return "", 0, 0, errInbox
	}
	if v := r.URL.Query().Get(AfterParam); v != "" {
		after, err = strconv.ParseInt(v, 10, 64)
		if err != nil || after < 0 {
			return "", 0, 0, errAfter
		}
	}
	return name, inbox, after, ""
}

// answerOf is msgs as the route answers them, an empty list for none. A
// do or a plan an ask sent for the owner (transcript.IsAskRelay) is
// framed as its relay, never handed over as text the owner typed.
func answerOf(msgs []store.InjectedMessage) answer {
	out := answer{Messages: make([]Message, 0, len(msgs))}
	for _, m := range msgs {
		body := m.Body
		if transcript.IsAskRelay(m.Ref) {
			body = transcript.Relayed("", body)
		}
		out.Messages = append(out.Messages, Message{ID: m.ID, Run: m.QueuedRun, Source: string(m.Source), Ref: m.Ref,
			Body: body, DeliveredAt: m.DeliveredAt.UTC()})
	}
	return out
}

// authenticate returns the task of the request's bearer token.
func (h *Handler) authenticate(r *http.Request) (int64, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return 0, false
	}
	task, err := h.tokens.Verify(strings.TrimSpace(token))
	return task, err == nil
}

// acquire takes one of task's slots and one of the shared slots, or
// neither when either is full.
func (h *Handler) acquire(task int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.inFlight[task] >= maxRequestsPerTask {
		return false
	}
	select {
	case h.slots <- struct{}{}:
	default:
		return false
	}
	h.inFlight[task]++
	return true
}

// release frees the slots acquire took for task.
func (h *Handler) release(task int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	<-h.slots
	if h.inFlight[task]--; h.inFlight[task] == 0 {
		delete(h.inFlight, task)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v) //nolint:errcheck // the client went away
}
