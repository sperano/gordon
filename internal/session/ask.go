package session

import (
	"net/http"

	"github.com/sperano/gordon/internal/store"
)

// An ask Session's turn on a task resumes the task's conversation
// (GET pathAskLatest, the same latest a run resumes) and uploads it when
// the turn ends (PUT pathAsk), with the ask token the turn's message
// carries: the task's asks continue one conversation, which its runs
// resume too, instead of every ask of a project sharing the Session's.

// guardAsk is guard for an ask Session's route: an ask token, never a
// task token.
func (h *Handler) guardAsk(op string, c call) http.HandlerFunc {
	return h.guardWith(op, credential{h.tokens.VerifyAsk, errAskAuth}, c)
}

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
