package session

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/mcp"
)

// A project's ask Session pulls the token of the turn it runs from the
// ask-token route (POST pathAskToken), with the project's Session
// credential (mcp.Keyring.MintSession): the task id and the request key
// the ask's header names, neither secret, and the token answered only
// while that ask is delivered to one of the project's Sessions and
// unanswered.

const (
	// maxAskTokenBody bounds the route's body: a task id, a request key
	// and a Session name.
	maxAskTokenBody = 4 << 10
	// stateTimeout bounds a database read the ask routes' token or the
	// ask-token route's answer depends on.
	stateTimeout = 10 * time.Second
	// maxAskTokenRequests bounds the ask-token route's requests in
	// flight, apart from the file transfers' slots (maxRequests), which a
	// transfer holds for up to TransferTimeout; more answer 503.
	maxAskTokenRequests = 4
)

// The ask-token route's refusals, the text of their body.
const (
	errSessionAuth = "an ask Session credential is required: Authorization: Bearer <token>"
	errAskBody     = `the body must be {"task_id": <Gordon task id>, "request_key": "<the ask's request key>"}, ` +
		`with "session" naming one of the project's ask Sessions when it has several`
	errNoAsk = "no ask on this task under this request key is delivered to the project's ask Session and " +
		"unanswered"
	errSeveralAsks = "the ask is delivered to several of the project's ask Sessions and unanswered: name the " +
		"Session (session)"
	errNoTurnToken = "this ask's turn carries no token"
)

// askTokenRequest is the ask-token route's body: the ask's task and
// request key (its header's), and the Session asking when the project
// has several with the ask ("" for any).
type askTokenRequest struct {
	TaskID  int64  `json:"task_id"`
	Request string `json:"request_key"`
	Session string `json:"session"`
}

// askTokenAnswer is the ask-token route's answer: the turn's token, as
// its message carries it.
type askTokenAnswer struct {
	Token string `json:"token"`
}

// askToken serves the ask-token route and records its result.
func (h *Handler) askToken(w http.ResponseWriter, r *http.Request) {
	h.observe(OpAskToken, h.serveAskToken(w, r))
}

// serveAskToken answers the token of the delivered, unanswered ask the
// body names on one of the credential's project's Sessions, holding one
// of the route's slots (maxAskTokenRequests) while it reads.
func (h *Handler) serveAskToken(w http.ResponseWriter, r *http.Request) string {
	if r.Header.Get("Origin") != "" {
		http.Error(w, errOrigin, http.StatusForbidden)
		return ResultRefused
	}
	project, err := h.tokens.VerifySession(auth.BearerToken(r.Header))
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-sessions"`)
		http.Error(w, errSessionAuth, http.StatusUnauthorized)
		return ResultRefused
	}
	req, ok := readAskTokenRequest(w, r)
	if !ok {
		http.Error(w, errAskBody, http.StatusBadRequest)
		return ResultInvalid
	}
	select {
	case h.tokenSlots <- struct{}{}:
		defer func() { <-h.tokenSlots }()
	default:
		http.Error(w, errBusy, http.StatusServiceUnavailable)
		return ResultUnavailable
	}
	sessions := h.sessions(project)
	if req.Session != "" {
		if !slices.Contains(sessions, req.Session) {
			http.Error(w, errNoAsk, http.StatusNotFound)
			return ResultNotFound
		}
		sessions = []string{req.Session}
	}
	return h.answerAskToken(r.Context(), w, req, sessions)
}

// answerAskToken answers the token of req's ask delivered to one of
// sessions and unanswered.
func (h *Handler) answerAskToken(ctx context.Context, w http.ResponseWriter, req askTokenRequest,
	sessions []string) string {
	if len(sessions) == 0 {
		http.Error(w, errNoAsk, http.StatusNotFound)
		return ResultNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	open, err := h.store.OpenAskDeliveries(ctx, req.TaskID, req.Request, sessions)
	switch {
	case err != nil:
		h.log.Error("read ask deliveries", "task", req.TaskID, "error", err)
		http.Error(w, errInternal, http.StatusInternalServerError)
		return ResultUnavailable
	case len(open) == 0:
		http.Error(w, errNoAsk, http.StatusNotFound)
		return ResultNotFound
	case len(open) > 1:
		http.Error(w, errSeveralAsks, http.StatusConflict)
		return ResultRefused
	}
	d := open[0]
	token, err := h.tokens.MintTurn(mcp.Turn{Task: d.TaskID, Variant: d.Variant, Request: d.Request,
		Planning: d.Planning})
	if err != nil {
		http.Error(w, errNoTurnToken, http.StatusNotFound)
		return ResultNotFound
	}
	writeJSON(w, askTokenAnswer{Token: token})
	return ResultOK
}

// readAskTokenRequest reads the route's body: one JSON object of
// askTokenRequest's fields alone, a positive task id, a command key and,
// when named, a Session name. false for any other body.
func readAskTokenRequest(w http.ResponseWriter, r *http.Request) (askTokenRequest, bool) {
	var req askTokenRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAskTokenBody))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return req, false
	}
	ok := req.TaskID > 0 && event.ValidCommandKey(req.Request, event.MaxCommandKeyLength) &&
		(req.Session == "" || validName(req.Session))
	return req, ok
}
