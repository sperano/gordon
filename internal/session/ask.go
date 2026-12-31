package session

import (
	"context"
	"errors"
	"net/http"

	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/store"
)

// An ask Session's turn on a task resumes the task's conversation
// (GET pathAskLatest, the same latest a run resumes) and uploads it when
// the turn ends (PUT pathAsk), with the ask token the turn's message
// carries: the task's asks continue one conversation, which its runs
// resume too, instead of every ask of a project sharing the Session's.

// guardAsk is guard for an ask Session's route: an ask token, never a
// task token (verifyAsk).
func (h *Handler) guardAsk(op string, c call) http.HandlerFunc {
	return h.guardWith(op, credential{h.verifyAsk, errAskAuth}, c)
}

// verifyAsk returns the task of an ask or planning token (Authenticate
// refuses the old deterministic ask tokens). An ask token, tied to its
// ask (mcp.Principal.Request), comes with the check that it is taken
// only while that ask is delivered and unanswered, or answered less than
// store.AskUploadGrace ago: the Session uploads the task's conversation
// once the turn's result reached its runtime, when Gordon may have
// recorded the reply.
func (h *Handler) verifyAsk(token string) (int64, stateCheck, error) {
	p, err := h.tokens.Authenticate(token)
	if err != nil || p.Task == 0 || !p.Ask {
		return 0, nil, errNotAsk
	}
	if p.Request == "" {
		return p.Task, nil, nil
	}
	return p.Task, func(ctx context.Context) error { return h.askLive(ctx, p) }, nil
}

// askLive is the state check of p, an ask token tied to its ask
// (verifyAsk).
func (h *Handler) askLive(ctx context.Context, p mcp.Principal) error {
	live, err := h.store.AskTokenLive(ctx, store.AskTokenClaim{Task: p.Task, Request: p.Request, Agent: p.Agent},
		store.AskUploadGrace)
	switch {
	case err != nil:
		h.log.Error("read ask state", "task", p.Task, "error", err)
		return errStateUnavailable
	case !live:
		return errNotAsk
	}
	return nil
}

// errNotAsk refuses a token that is no ask token, or one whose ask is
// not under way.
var errNotAsk = errors.New("no ask token under way")

// putAsk stores the body as the ask conversation of the ask token's
// task, under the task's session id: the task's latest from then on,
// which its next ask and its next run resume.
func (h *Handler) putAsk(w http.ResponseWriter, r *http.Request, task int64) string {
	body, result := h.readFile(w, r)
	if body == nil {
		return result
	}
	s, err := h.store.PutAskSession(r.Context(), task, ID(task), body)
	return h.stored(w, s, err, "task", task, "origin", store.OriginAsk)
}
