package session

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Prefix is the session routes' path prefix, on the agent listener.
const Prefix = "/v2/sessions/"

// Routes, under Prefix: a run's file by its Kelos Task UID, an upload by
// the run's name and generation (a pod reads both from its labels, never
// its Task's UID), and the task's latest.
const (
	pathRun    = Prefix + "{uid}"
	pathNamed  = Prefix + "run/{name}/{inbox}"
	pathLatest = Prefix + "latest"
)

const (
	// MaxBytes caps one session file. A long Claude Code run writes a
	// few MiB of JSONL (tool results included); the cap leaves an order
	// of magnitude above that and bounds the memory one upload takes.
	MaxBytes = 64 << 20
	// maxRequests bounds the session requests in flight (each may hold a
	// whole file in memory); more answer 503.
	maxRequests = 2
	// maxRequestsPerTask bounds one task's session requests in flight,
	// so one token cannot take every slot from the other tasks.
	maxRequestsPerTask = 1
	// maxUIDLength bounds a Task UID (Kubernetes UIDs are 36 characters).
	maxUIDLength = 64
	// TransferTimeout bounds one request, its body and its answer: the
	// listener's own timeouts are sized for small MCP messages.
	TransferTimeout = 2 * time.Minute
)

// Answer headers naming a downloaded file.
const (
	HeaderSessionID = "X-Gordon-Session-Id"
	HeaderTaskUID   = "X-Gordon-Task-Uid"
	HeaderRunName   = "X-Gordon-Run-Name"
	HeaderSHA256    = "X-Gordon-Session-Sha256"
)

// contentType is a session file's media type: JSON lines.
const contentType = "application/x-ndjson"

// Refusals, the text of their body.
const (
	errOrigin   = "requests from a browser origin are refused"
	errAuth     = "a task token is required: Authorization: Bearer <token>"
	errBusy     = "busy"
	errTooLarge = "session file too large"
	errEmpty    = "empty session file"
	errBody     = "could not read the session file"
	errUID      = "uid must be a Kelos Task UID"
	errName     = "name must be a Kelos Task name"
	errInbox    = "inbox must be the run's generation, its gordon.spe.quebec/inbox pod label"
	errNotRun   = "not a run of this task"
	errNone     = "no session"
	errInternal = "internal error"
)

// Operations and results, the fixed label sets of Observer.
const (
	OpPut    = "put"
	OpGet    = "get"
	OpLatest = "latest"

	ResultOK          = "ok"
	ResultInvalid     = "invalid"
	ResultRefused     = "refused"
	ResultNotFound    = "not_found"
	ResultUnavailable = "unavailable"
)

// Ops and Results are the label values Observer reports.
var (
	Ops     = []string{OpPut, OpGet, OpLatest}
	Results = []string{ResultOK, ResultInvalid, ResultRefused, ResultNotFound, ResultUnavailable}
)

// uidPattern is the shape agent_sessions accepts for a Task UID.
var uidPattern = regexp.MustCompile(`^[0-9a-f-]+$`)

// namePattern is the shape of a Kelos Task name (a DNS subdomain, at
// most run.MaxNameLength long to fit its kelos.dev/task label).
var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// Store is what the handler reads and writes (internal/store).
type Store interface {
	PutSession(ctx context.Context, p store.SessionPut) (store.Session, error)
	SessionOf(ctx context.Context, vikunjaID int64, uid string) (store.Session, error)
	LatestSession(ctx context.Context, vikunjaID int64) (store.Session, error)
}

// Verifier returns the Vikunja task a token was minted for (mcp.Keyring).
type Verifier interface {
	Verify(token string) (int64, error)
}

// Observer records one request: its operation (Ops) and result
// (Results).
type Observer func(op, result string)

// Handler serves the session routes.
type Handler struct {
	tokens  Verifier
	store   Store
	observe Observer
	log     *slog.Logger
	slots   chan struct{}
	// mu guards inFlight, the session requests in flight by task.
	mu       sync.Mutex
	inFlight map[int64]int
	// maxBytes caps an upload: MaxBytes.
	maxBytes int64
}

// New returns the handler verifying tokens with tokens and storing
// through st. observe may be nil.
func New(tokens Verifier, st Store, observe Observer, log *slog.Logger) *Handler {
	if observe == nil {
		observe = func(string, string) {}
	}
	return &Handler{tokens: tokens, store: st, observe: observe, log: log, slots: make(chan struct{}, maxRequests),
		inFlight: map[int64]int{}, maxBytes: MaxBytes}
}

// Register routes the session paths on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("PUT "+pathRun, h.guard(OpPut, h.put))
	mux.HandleFunc("PUT "+pathNamed, h.guard(OpPut, h.putNamed))
	mux.HandleFunc("GET "+pathRun, h.guard(OpGet, h.get))
	mux.HandleFunc("GET "+pathLatest, h.guard(OpLatest, h.latest))
}

// call is one authenticated request's handler: it answers and returns
// its result.
type call func(w http.ResponseWriter, r *http.Request, task int64) string

// guard checks what every route needs (no browser origin, a task token,
// a free slot), extends the connection's deadlines for a file transfer,
// then runs c and records its result.
func (h *Handler) guard(op string, c call) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.observe(op, h.serve(w, r, c))
	}
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, c call) string {
	// A browser page could reach the listener through DNS rebinding: it
	// sends an Origin, an agent's client does not.
	if r.Header.Get("Origin") != "" {
		http.Error(w, errOrigin, http.StatusForbidden)
		return ResultRefused
	}
	task, ok := h.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-sessions"`)
		http.Error(w, errAuth, http.StatusUnauthorized)
		return ResultRefused
	}
	if !h.acquire(task) {
		http.Error(w, errBusy, http.StatusServiceUnavailable)
		return ResultUnavailable
	}
	defer h.release(task)
	deadline := time.Now().Add(TransferTimeout)
	rc := http.NewResponseController(w)
	// A server without deadlines (a test's) has none to extend.
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	return c(w, r.WithContext(ctx), task)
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

// authenticate returns the Vikunja task of the request's bearer token.
func (h *Handler) authenticate(r *http.Request) (int64, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return 0, false
	}
	task, err := h.tokens.Verify(strings.TrimSpace(token))
	return task, err == nil
}

// validUID reports whether uid has a Task UID's shape.
func validUID(uid string) bool {
	return len(uid) <= maxUIDLength && uidPattern.MatchString(uid)
}

// validName reports whether name has a Kelos Task name's shape.
func validName(name string) bool {
	return len(name) <= run.MaxNameLength && namePattern.MatchString(name)
}

// put stores the body as the session file of run {uid} of the token's
// task, under the session id Gordon chose for the task.
func (h *Handler) put(w http.ResponseWriter, r *http.Request, task int64) string {
	uid := r.PathValue("uid")
	if !validUID(uid) {
		http.Error(w, errUID, http.StatusBadRequest)
		return ResultInvalid
	}
	return h.upload(w, r, store.SessionPut{VikunjaID: task, TaskUID: uid})
}

// putNamed stores the body as the session file of the token's task's
// run named {name}, under that run's current Task UID, while that Task
// is generation {inbox}: a pod of a replaced generation is refused.
func (h *Handler) putNamed(w http.ResponseWriter, r *http.Request, task int64) string {
	name := r.PathValue("name")
	if !validName(name) {
		http.Error(w, errName, http.StatusBadRequest)
		return ResultInvalid
	}
	inbox, err := strconv.ParseInt(r.PathValue("inbox"), 10, 64)
	if err != nil || inbox <= 0 {
		http.Error(w, errInbox, http.StatusBadRequest)
		return ResultInvalid
	}
	return h.upload(w, r, store.SessionPut{VikunjaID: task, RunName: name, InboxID: inbox})
}

// upload reads the request's body into p and stores it under the
// session id Gordon chose for the task.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request, p store.SessionPut) string {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		http.Error(w, errTooLarge, http.StatusRequestEntityTooLarge)
		return ResultInvalid
	case err != nil:
		// The client went away or stalled past the deadline.
		http.Error(w, errBody, http.StatusBadRequest)
		return ResultInvalid
	case len(body) == 0:
		http.Error(w, errEmpty, http.StatusBadRequest)
		return ResultInvalid
	}
	p.SessionID, p.Body = ID(p.VikunjaID), body
	s, err := h.store.PutSession(r.Context(), p)
	if errors.Is(err, store.ErrNotTaskRun) {
		http.Error(w, errNotRun, http.StatusNotFound)
		return ResultNotFound
	}
	if err != nil {
		h.log.Error("store session", "task", p.VikunjaID, "uid", p.TaskUID, "run", p.RunName, "inbox", p.InboxID,
			"error", err)
		http.Error(w, errInternal, http.StatusInternalServerError)
		return ResultUnavailable
	}
	writeJSON(w, putAnswer{TaskUID: s.TaskUID, RunName: s.RunName, SessionID: s.SessionID, Bytes: s.Bytes,
		SHA256: hex.EncodeToString(s.SHA256)})
	return ResultOK
}

// putAnswer is what a stored upload answers.
type putAnswer struct {
	TaskUID   string `json:"task_uid"`
	RunName   string `json:"run_name"`
	SessionID string `json:"session_id"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v) //nolint:errcheck // the client went away
}

// get answers the session file of run {uid} of the token's task.
func (h *Handler) get(w http.ResponseWriter, r *http.Request, task int64) string {
	uid := r.PathValue("uid")
	if !validUID(uid) {
		http.Error(w, errUID, http.StatusBadRequest)
		return ResultInvalid
	}
	s, err := h.store.SessionOf(r.Context(), task, uid)
	return h.download(w, task, s, err)
}

// latest answers the session file of the token's task written last.
func (h *Handler) latest(w http.ResponseWriter, r *http.Request, task int64) string {
	s, err := h.store.LatestSession(r.Context(), task)
	return h.download(w, task, s, err)
}

// download writes s, or the refusal of its read's err.
func (h *Handler) download(w http.ResponseWriter, task int64, s store.Session, err error) string {
	if errors.Is(err, store.ErrNoSession) {
		http.Error(w, errNone, http.StatusNotFound)
		return ResultNotFound
	}
	if err != nil {
		h.log.Error("read session", "task", task, "error", err)
		http.Error(w, errInternal, http.StatusInternalServerError)
		return ResultUnavailable
	}
	hd := w.Header()
	hd.Set("Content-Type", contentType)
	hd.Set("Content-Length", strconv.Itoa(len(s.Body)))
	hd.Set("Cache-Control", "no-store")
	hd.Set(HeaderSessionID, s.SessionID)
	hd.Set(HeaderTaskUID, s.TaskUID)
	hd.Set(HeaderRunName, s.RunName)
	hd.Set(HeaderSHA256, hex.EncodeToString(s.SHA256))
	w.Write(s.Body) //nolint:errcheck // the client went away
	return ResultOK
}
