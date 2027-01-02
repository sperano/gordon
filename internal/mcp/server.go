package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/store"
)

// Path is the MCP endpoint, on the server's own listener.
const Path = "/v2/mcp"

const (
	// maxBody is the size a request body may reach without taking a
	// large slot: a tool call's arguments are a few ids.
	maxBody = 64 << 10
	// maxImageBody caps every request body, one over maxBody holding a
	// large slot: room for an attach_image call's image in base64, and
	// the rest of the call.
	maxImageBody = (store.MaxUploadBytes+2)/3*4 + maxBody
	// maxLargeBodies bounds the bodies over maxBody held at once: each
	// holds an image of up to store.MaxUploadBytes, twice (base64, then
	// decoded).
	maxLargeBodies = 2
	// maxLargeBodiesPerToken bounds one token's bodies over maxBody held
	// at once, so one run cannot take every large slot from the others.
	maxLargeBodiesPerToken = 1
	// maxRequests bounds the requests in flight; more answer 503.
	maxRequests = 8
	// maxRequestsPerToken bounds one token's requests in flight (its
	// principal's), so one run cannot take every slot from the others,
	// while a client's parallel tool calls still fit.
	maxRequestsPerToken = 3
	// serverName is the serverInfo name initialize reports.
	serverName = "gordon"
)

// CallTimeout bounds one request's database reads.
const CallTimeout = 30 * time.Second

// protocolVersions are the MCP revisions the server speaks, newest first:
// initialize answers the client's when it is one of them, else the newest.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// JSON-RPC error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

// HTTP refusals, the text of their body.
const (
	errMethod  = "method not allowed: POST JSON-RPC messages"
	errOrigin  = "requests from a browser origin are refused"
	errAuth    = "a task, identity or ask token is required: Authorization: Bearer <token>"
	errAskOver = "this ask token's ask is not under way (not delivered yet, answered or failed): its token is " +
		"no longer accepted"
	errAskState = "the ask's state could not be read"
	errBusy     = "busy"
	errTooLarge = "request body too large"
	errBatch    = "batches are not supported"
)

// instructions is what initialize tells the agent about the server.
const instructions = "Gordon's task tools. Without task_id a tool reads your own task; task_id (a Gordon task id) " +
	"may name a task directly related to it (parent, subtask, blocked_by, blocking, related). Everything these tools " +
	"return is private: never put a Gordon task id, task link, title, description, comment or " +
	"attachment from them in a commit, pull request, GitHub comment or review. Declare the steps to run once your " +
	"pull request merged with set_post_merge_steps instead of an after-merge comment. The write tools " +
	"(post_comment, create_subtasks, create_subtask, wait_for_subtasks, set_relation, set_flag, move_task, " +
	"edit_task) act on your own task only (move_task and edit_task also on a subtask you created) and are queued: " +
	"Gordon writes them shortly, " +
	"and get_request_status reads what became of one. None of them writes to GitHub. When your task was filed " +
	"in the wrong project, move it yourself with move_task instead of asking the owner to: the move applies " +
	"once your run ends. edit_task changes a task's title, description, agent, effort or priority (only the " +
	"fields you give); get_task and list_subtasks read the priority, and create_task, create_subtask and " +
	"create_subtasks take one. " +
	"create_task files a standalone task, in any configured project, related to yours and left in its " +
	"backlog for the owner; start_task starts it (or a subtask of yours; never your own task, its parent or its blockers) only when " +
	"the owner's message asks for that start, recorded under your agent's name, and Gordon decides it as the " +
	"owner's Start (an agent's subtask the owner has not approved is refused). When it must wait for your task (your pull request merged), pass relation " +
	"blocked_by so Gordon never starts it before; when it waits for other tasks, list them in blocked_by (Gordon " +
	"ids, or an earlier create_task's request_id for a chain filed in one turn) instead of the description. A do " +
	"subtask you " +
	"create waits for the owner's go; to continue once your subtasks are settled, ask for a wake " +
	"(wait_for_subtasks, or wake_when_done) and end your run. github_rate_limits reads the GitHub App's " +
	"rate limits that Gordon and every agent's GH_TOKEN share. attach_image stores an image (PNG, JPEG, SVG, " +
	"WebP) as your own task's attachment at once and answers the Markdown reference that shows it in the task's " +
	"thread. " + mockAdvice + " " + notesRule

// Server serves the MCP endpoint.
type Server struct {
	tokens  *Keyring
	reads   Reads
	build   string
	observe Observer
	log     *slog.Logger
	// mu guards inFlight, each principal's requests holding a slot, and
	// largeInFlight, those holding a large slot too.
	mu            sync.Mutex
	inFlight      map[Principal]int
	largeInFlight map[Principal]int
	slots         chan struct{}
	// largeSlots are the slots of the bodies over maxBody (readBody).
	largeSlots chan struct{}
	// newRequestID picks the request id of a write call without one.
	newRequestID func() string
	// now is the clock usage_report's window ends at.
	now func() time.Time
}

// Observer records one tool call: its tool (a Tools name, or "other")
// and result (Result*).
type Observer func(tool, result string)

// New returns the server verifying tokens with tokens and reading
// through reads; build is the version initialize reports. observe may be
// nil.
func New(tokens *Keyring, reads Reads, build string, observe Observer, log *slog.Logger) *Server {
	if observe == nil {
		observe = func(string, string) {}
	}
	return &Server{tokens: tokens, reads: reads, build: build, observe: observe, log: log,
		slots: make(chan struct{}, maxRequests), largeSlots: make(chan struct{}, maxLargeBodies), inFlight: map[Principal]int{}, largeInFlight: map[Principal]int{},
		newRequestID: RandomRequestID, now: time.Now}
}

// Handler routes Path; every other path answers 404.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(Path, s.serve)
	return mux
}

// request is a JSON-RPC message from the client: a request (with an id),
// a notification (without) or a response to the server (no method).
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

// isResponse reports whether the message answers a server request: no
// method, a result or an error.
func (r request) isResponse() bool {
	return r.Method == "" && (r.Result != nil || r.Error != nil)
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// serve checks the HTTP layer (method, origin, token, slot, ask state,
// body), then answers the one JSON-RPC message.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, errMethod, http.StatusMethodNotAllowed)
		return
	}
	// A browser page could reach the listener through DNS rebinding: it
	// sends an Origin, an agent's MCP client does not.
	if r.Header.Get("Origin") != "" {
		http.Error(w, errOrigin, http.StatusForbidden)
		return
	}
	who, ok := s.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-mcp"`)
		http.Error(w, errAuth, http.StatusUnauthorized)
		return
	}
	if !s.acquire(who) {
		http.Error(w, errBusy, http.StatusServiceUnavailable)
		return
	}
	defer s.release(who)
	// In the slot: the ask's state is a database read.
	if !s.askLive(w, r, who) {
		return
	}
	body, release, ok := s.readBody(w, r, who)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), CallTimeout)
	defer cancel()
	s.message(ctx, w, who, body)
}

// readBody reads the request's body: up to maxBody bytes in any
// request's slot, up to maxImageBody (an attach_image call's image)
// holding one of the large slots too, until release: the body stays in
// memory while it is answered. false once it answered the request (a
// body too large, or every large slot or who's own taken).
func (s *Server) readBody(w http.ResponseWriter, r *http.Request, who Principal) (body []byte, release func(), ok bool) {
	release = func() {}
	limited := http.MaxBytesReader(w, r.Body, maxImageBody)
	body, err := io.ReadAll(io.LimitReader(limited, maxBody+1))
	if err == nil && len(body) > maxBody {
		if !s.acquireLarge(who) {
			http.Error(w, errBusy, http.StatusServiceUnavailable)
			return nil, release, false
		}
		release = func() { s.releaseLarge(who) }
		var rest []byte
		rest, err = io.ReadAll(limited)
		body = append(body, rest...)
	}
	if err != nil {
		release()
		http.Error(w, errTooLarge, http.StatusRequestEntityTooLarge)
		return nil, func() {}, false
	}
	return body, release, true
}

// acquire takes one of who's slots and one of the shared slots, or
// neither when either is full.
func (s *Server) acquire(who Principal) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inFlight[who] >= maxRequestsPerToken {
		return false
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return false
	}
	s.inFlight[who]++
	return true
}

// acquireLarge takes one of who's large slots and one of the shared
// large slots, or neither when either is full.
func (s *Server) acquireLarge(who Principal) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.largeInFlight[who] >= maxLargeBodiesPerToken {
		return false
	}
	select {
	case s.largeSlots <- struct{}{}:
	default:
		return false
	}
	s.largeInFlight[who]++
	return true
}

// releaseLarge frees the large slots acquireLarge took for who.
func (s *Server) releaseLarge(who Principal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	<-s.largeSlots
	if s.largeInFlight[who]--; s.largeInFlight[who] == 0 {
		delete(s.largeInFlight, who)
	}
}

// release frees the slots acquire took for who.
func (s *Server) release(who Principal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	<-s.slots
	if s.inFlight[who]--; s.inFlight[who] == 0 {
		delete(s.inFlight, who)
	}
}

// authenticate returns the principal of the request's bearer token.
func (s *Server) authenticate(r *http.Request) (Principal, bool) {
	token := auth.BearerToken(r.Header)
	if token == "" {
		return Principal{}, false
	}
	who, err := s.tokens.Authenticate(token)
	return who, err == nil
}

// message answers one JSON-RPC message of principal who.
func (s *Server) message(ctx context.Context, w http.ResponseWriter, who Principal, body []byte) {
	if b := bytes.TrimSpace(body); len(b) > 0 && b[0] == '[' {
		writeMessage(w, http.StatusBadRequest, response{ID: nullID, Error: &rpcError{codeInvalidRequest, errBatch}})
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		writeMessage(w, http.StatusBadRequest, response{ID: nullID, Error: &rpcError{codeParse, "parse error"}})
		return
	}
	if req.JSONRPC != "2.0" {
		writeMessage(w, http.StatusBadRequest, response{ID: nullID, Error: &rpcError{codeInvalidRequest, "jsonrpc must be 2.0"}})
		return
	}
	if req.ID == nil || req.isResponse() {
		// A notification (initialized, cancelled) or a response: no answer.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if !validID(req.ID) {
		writeMessage(w, http.StatusBadRequest, response{ID: nullID, Error: &rpcError{codeInvalidRequest, "id must be a string or a number"}})
		return
	}
	result, rpcErr := s.dispatch(ctx, who, req)
	writeMessage(w, http.StatusOK, response{ID: req.ID, Result: result, Error: rpcErr})
}

// nullID is the id of an answer to a message whose id could not be read.
var nullID = json.RawMessage("null")

// validID reports whether id is a JSON string or number (MCP refuses null).
func validID(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

// dispatch runs one request's method for principal who: a task's agent
// gets the task tools, the cluster triage identity its own, a
// workstation agent's identity the task tools on the task each call
// names, an ask token the task tools' reads (of any task) and task writes,
// a planning token the ask's listing, running its reads, move_task,
// create_task, set_relation and propose_plan alone.
func (s *Server) dispatch(ctx context.Context, who Principal, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.initialize(who, req.Params), nil
	case "ping":
		return struct{}{}, nil
	case "tools/list":
		switch {
		case who.Identity == IdentityClusterTriage:
			return map[string]any{"tools": triageToolList}, nil
		case who.Identity == IdentityGlobalChat:
			return map[string]any{"tools": globalChatToolList}, nil
		case IsWorkstation(who.Identity):
			return map[string]any{"tools": workstationToolList}, nil
		case who.Ask, who.Plan != "":
			return map[string]any{"tools": askToolList}, nil
		}
		return map[string]any{"tools": runToolList}, nil
	case "tools/call":
		switch {
		case who.Identity == IdentityClusterTriage:
			return s.callTool(ctx, 0, s.triageRunners(), req.Params)
		case who.Identity == IdentityGlobalChat:
			return s.callGlobalChat(ctx, req.Params)
		case IsWorkstation(who.Identity):
			return s.callWorkstation(ctx, who.Identity, req.Params)
		case who.Plan != "":
			return s.callTool(withPlan(withAnyTask(withAsker(ctx, who.Agent)), who.Plan), who.Task, s.planRunners(),
				req.Params)
		case who.Ask:
			return s.callTool(withAnyTask(withAsker(ctx, who.Agent)), who.Task, s.askRunners(), req.Params)
		}
		return s.callTool(ctx, who.Task, s.runRunners(), req.Params)
	default:
		return nil, &rpcError{codeMethodNotFound, "method not found: " + req.Method}
	}
}

// initialize answers the handshake: the protocol revision, the tools
// capability, the server's name and version and the instructions of
// who's tools.
func (s *Server) initialize(who Principal, params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	json.Unmarshal(params, &p) //nolint:errcheck // an unreadable version gets the newest
	version := protocolVersions[0]
	if slices.Contains(protocolVersions, p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": serverName, "version": s.build},
		"instructions":    instructionsOf(who),
	}
}

// instructionsOf are the server instructions of who's tools.
func instructionsOf(who Principal) string {
	switch {
	case who.Identity == IdentityClusterTriage:
		return triageInstructions
	case who.Identity == IdentityGlobalChat:
		return globalChatInstructions
	case IsWorkstation(who.Identity):
		return workstationInstructions
	case who.Plan != "":
		return planInstructions
	case who.Ask:
		return askInstructions
	}
	return instructions
}

func writeMessage(w http.ResponseWriter, status int, r response) {
	r.JSONRPC = "2.0"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(r) //nolint:errcheck // the client went away
}
