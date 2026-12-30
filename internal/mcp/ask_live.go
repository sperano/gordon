package mcp

import (
	"context"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// AskStates reads whether an ask token tied to its ask (MintAskFor) is
// accepted (store.Store.AskTokenLive): its ask delivered and its reply
// not recorded, or recorded less than grace ago.
type AskStates interface {
	AskTokenLive(ctx context.Context, c store.AskTokenClaim, grace time.Duration) (bool, error)
}

// askLive reports whether who's request goes on: any principal but an
// ask token tied to its ask does, and such a token only while its ask is
// delivered and unanswered (the MCP server takes no grace: a turn's tool
// calls come before its reply). It answers the refusal otherwise: 401
// for an ask not under way, or without Reads.Asks to read it; 503 when
// its state cannot be read.
func (s *Server) askLive(w http.ResponseWriter, r *http.Request, who Principal) bool {
	if who.Request == "" {
		return true
	}
	live := false
	if s.reads.Asks != nil {
		ctx, cancel := context.WithTimeout(r.Context(), CallTimeout)
		defer cancel()
		var err error
		live, err = s.reads.Asks.AskTokenLive(ctx, store.AskTokenClaim{Task: who.Task, Request: who.Request,
			Agent: who.Agent}, 0)
		if err != nil {
			s.log.Error("read ask state", "task", who.Task, "error", err)
			http.Error(w, errAskState, http.StatusServiceUnavailable)
			return false
		}
	}
	if !live {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon-mcp"`)
		http.Error(w, errAskOver, http.StatusUnauthorized)
	}
	return live
}
