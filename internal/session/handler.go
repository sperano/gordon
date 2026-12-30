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
	"sync"
	"time"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Prefix is the session routes' path prefix, on the agent listener.
const Prefix = "/v2/sessions/"

// Routes, under Prefix: a run's file by its Kelos Task UID, an upload by
// the run's name and generation (a pod reads both from its labels, never
// its Task's UID), and the task's latest; and an ask Session's, with an
// ask token: its upload of the task's conversation and the task's latest.
const (
	pathRun       = Prefix + "{uid}"
	pathNamed     = Prefix + "run/{name}/{inbox}"
	pathLatest    = Prefix + "latest"
	pathAsk       = Prefix + "ask"
	pathAskLatest = Prefix + "ask/latest"
	pathAskToken  = Prefix + "ask-token"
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
	errAskAuth  = "an ask token is required: Authorization: Bearer <token>"
	errBusy     = "busy"
	errEmpty    = "empty session file"
	errBody     = "could not read the session file"
	errUID      = "uid must be a Kelos Task UID"
	errName     = "name must be a Kelos Task name"
	errInbox    = "inbox must be the run's generation, its gordon.spe.quebec/inbox pod label"
	errNotRun   = "not a run of this task"
	errNone     = "no session"
	errInternal = "internal error"
)

// errTooLarge refuses an upload past MaxBytes: the conversation is past
// the cap, and the next turn starts a fresh one.
var errTooLarge = "session file too large: past the " + strconv.Itoa(MaxBytes>>20) +
	" MiB cap, start a fresh conversation"

// Operations and results, the fixed label sets of Observer.
const (
	OpPut       = "put"
	OpGet       = "get"
	OpLatest    = "latest"
	OpAskPut    = "ask_put"
	OpAskLatest = "ask_latest"
	OpAskToken  = "ask_token"

	ResultOK          = "ok"
	ResultInvalid     = "invalid"
	ResultRefused     = "refused"
	ResultNotFound    = "not_found"
	ResultUnavailable = "unavailable"
)

// Ops and Results are the label values Observer reports.
var (
	Ops     = []string{OpPut, OpGet, OpLatest, OpAskPut, OpAskLatest, OpAskToken}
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
	SessionOf(ctx context.Context, taskID int64, uid string) (store.Session, error)
	LatestSession(ctx context.Context, taskID int64) (store.Session, error)
	PutAskSession(ctx context.Context, taskID int64, sessionID string, body []byte) (store.Session, error)
	// AskTokenLive reports whether an ask token tied to its ask is
	// accepted: its ask delivered, and unanswered or answered less than
	// a grace ago.
	AskTokenLive(ctx context.Context, c store.AskTokenClaim, grace time.Duration) (bool, error)
	// OpenAskDeliveries are a task's delivered, unanswered asks under a
	// request key on some Sessions (the ask-token route).
	OpenAskDeliveries(ctx context.Context, task int64, request string, sessions []string) ([]store.AskDelivery, error)
}

// Keys verifies and mints the tokens the routes take and answer
// (mcp.Keyring): the task a task token was minted for (Verify), the
// principal of any token (Authenticate: the ask routes take an ask
// token, never a task token), the project of a Session credential
// (VerifySession) and the token of an ask's turn (MintTurn).
type Keys interface {
	Verify(token string) (int64, error)
	Authenticate(token string) (mcp.Principal, error)
	VerifySession(token string) (string, error)
	MintTurn(t mcp.Turn) (string, error)
}

// ProjectSessions are the names of a project's ask Sessions (its ask
// session and fan-out sessions, profile.Project.FanOut); none for a
// project that is not configured or has none.
type ProjectSessions func(project string) []string

// Observer records one request: its operation (Ops) and result
// (Results).
type Observer func(op, result string)

// Handler serves the session routes.
type Handler struct {
	tokens   Keys
	store    Store
	sessions ProjectSessions
	observe  Observer
	log      *slog.Logger
	slots    chan struct{}
	// tokenSlots are the ask-token route's (maxAskTokenRequests).
	tokenSlots chan struct{}
	// mu guards inFlight, the session requests in flight by task.
	mu       sync.Mutex
	inFlight map[int64]int
	// maxBytes caps an upload: MaxBytes.
	maxBytes int64
}

// New returns the handler verifying and minting tokens with tokens,
// storing through st and reading each project's ask Sessions from
// sessions (nil: the ask-token route answers no ask). observe may be nil.
func New(tokens Keys, st Store, sessions ProjectSessions, observe Observer, log *slog.Logger) *Handler {
	if observe == nil {
		observe = func(string, string) {}
	}
	if sessions == nil {
		sessions = func(string) []string { return nil }
	}
	return &Handler{tokens: tokens, store: st, sessions: sessions, observe: observe, log: log,
		slots: make(chan struct{}, maxRequests), tokenSlots: make(chan struct{}, maxAskTokenRequests), inFlight: map[int64]int{}, maxBytes: MaxBytes}
}

// Register routes the session paths on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("PUT "+pathRun, h.guard(OpPut, h.put))
	mux.HandleFunc("PUT "+pathNamed, h.guard(OpPut, h.putNamed))
	mux.HandleFunc("GET "+pathRun, h.guard(OpGet, h.get))
	mux.HandleFunc("GET "+pathLatest, h.guard(OpLatest, h.latest))
	mux.HandleFunc("PUT "+pathAsk, h.guardAsk(OpAskPut, h.putAsk))
	mux.HandleFunc("GET "+pathAskLatest, h.guardAsk(OpAskLatest, h.latest))
	mux.HandleFunc("POST "+pathAskToken, h.askToken)
}

// call is one authenticated request's handler: it answers and returns
// its result.
type call func(w http.ResponseWriter, r *http.Request, task int64) string

// credential is how a route authenticates: the verify of its token kind,
// which answers the token's task and, for a token whose acceptance
// depends on stored state, the check reading it (nil for none), and the
// refusal naming it.
type credential struct {
	verify  func(token string) (int64, stateCheck, error)
	refusal string
}

// stateCheck reads whether a verified token is still accepted, once the
// request holds its slot: nil when it is, errStateUnavailable when its
// state cannot be read, any other error when it is not.
type stateCheck func(ctx context.Context) error

// errStateUnavailable is a stateCheck's failure to read what a token's
// acceptance depends on: the request answers 503, not 401.
var errStateUnavailable = errors.New("token state unavailable")

// guard checks what every run route needs (no browser origin, a task
// token, a free slot), extends the connection's deadlines for a file
// transfer, then runs c and records its result.
func (h *Handler) guard(op string, c call) http.HandlerFunc {
	verify := func(token string) (int64, stateCheck, error) {
		task, err := h.tokens.Verify(token)
		return task, nil, err
	}
	return h.guardWith(op, credential{verify, errAuth}, c)
}

func (h *Handler) guardWith(op string, cred credential, c call) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.observe(op, h.serve(w, r, cred, c))
	}
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, cred credential, c call) string {
	// A browser page could reach the listener through DNS rebinding: it
	// sends an Origin, an agent's client does not.
	if r.Header.Get("Origin") != "" {
		http.Error(w, errOrigin, http.StatusForbidden)
		return ResultRefused
	}
	task, check, err := authenticate(r, cred.verify)
	if err != nil {
		return refuse(w, cred.refusal)
	}
	if !h.acquire(task) {
		http.Error(w, errBusy, http.StatusServiceUnavailable)
		return ResultUnavailable
	}
	defer h.release(task)
	if result, ok := h.checkState(r.Context(), w, check, cred.refusal); !ok {
		return result
	}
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

// authenticate returns the task of the request's bearer token, as
// verify reads it.
func authenticate(r *http.Request, verify func(string) (int64, stateCheck, error)) (int64, stateCheck, error) {
	token := auth.BearerToken(r.Header)
	if token == "" {
		return 0, nil, errNoToken
	}
	return verify(token)
}

// refuse answers 401 with refusal, the route's credential's.
func refuse(w http.ResponseWriter, refusal string) string {
	w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-sessions"`)
	http.Error(w, refusal, http.StatusUnauthorized)
	return ResultRefused
}

// checkState runs check (none: nothing to read) within stateTimeout;
// false once it answered the request: 503 when the state cannot be read,
// 401 (refusal) when the token is no longer accepted.
func (h *Handler) checkState(ctx context.Context, w http.ResponseWriter, check stateCheck,
	refusal string) (string, bool) {
	if check == nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	err := check(ctx)
	switch {
	case errors.Is(err, errStateUnavailable):
		http.Error(w, errInternal, http.StatusServiceUnavailable)
		return ResultUnavailable, false
	case err != nil:
		return refuse(w, refusal), false
	}
	return "", true
}

// errNoToken is a request without a bearer token.
var errNoToken = errors.New("no bearer token")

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
	return h.upload(w, r, store.SessionPut{TaskID: task, TaskUID: uid})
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
	return h.upload(w, r, store.SessionPut{TaskID: task, RunName: name, InboxID: inbox})
}

// upload reads the request's body into p and stores it under the
// session id Gordon chose for the task.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request, p store.SessionPut) string {
	body, result := h.readFile(w, r)
	if body == nil {
		return result
	}
	p.SessionID, p.Body = ID(p.TaskID), body
	s, err := h.store.PutSession(r.Context(), p)
	return h.stored(w, s, err, "task", p.TaskID, "uid", p.TaskUID, "run", p.RunName, "inbox", p.InboxID)
}

// readFile reads an upload's body, at most maxBytes; nil and the
// result of the refusal it answered when it is too large, unreadable or
// empty.
func (h *Handler) readFile(w http.ResponseWriter, r *http.Request) ([]byte, string) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		http.Error(w, errTooLarge, http.StatusRequestEntityTooLarge)
		return nil, ResultInvalid
	case err != nil:
		// The client went away or stalled past the deadline.
		http.Error(w, errBody, http.StatusBadRequest)
		return nil, ResultInvalid
	case len(body) == 0:
		http.Error(w, errEmpty, http.StatusBadRequest)
		return nil, ResultInvalid
	}
	return body, ""
}

// stored answers a stored upload s, or the refusal of its write's err,
// logged with attrs.
func (h *Handler) stored(w http.ResponseWriter, s store.Session, err error, attrs ...any) string {
	if errors.Is(err, store.ErrNotTaskRun) {
		http.Error(w, errNotRun, http.StatusNotFound)
		return ResultNotFound
	}
	if err != nil {
		h.log.Error("store session", append(attrs, "error", err)...)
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

// latest answers the session file of the token's task written last: a
// run's or its ask conversation's, whichever was written last.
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
