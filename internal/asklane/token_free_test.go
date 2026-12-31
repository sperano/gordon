package asklane

import (
	"context"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/route"
)

// tokenScheme opens every token Gordon mints (mcp's token prefix and
// separator).
const tokenScheme = "gmcp1_"

// TestNoMessageCarriesAToken: whatever the path (a task's ask, an
// ask-first task's first ask, a project chat, a planning request, a
// global chat), the message the Session receives holds no token, with
// Tokens a real keyring minting each turn's: what the model reads ends
// in the Session's logs. Every path but the global chat's says the hook
// hands the turn's token over.
func TestNoMessageCarriesAToken(t *testing.T) {
	keys, err := mcp.NewKeyring([]byte(strings.Repeat("k", mcp.MinKeyBytes)))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		h         func(rt *fakeRuntime) *harness
		a         func(t *testing.T) action.Action
		tokenLine bool
	}{
		{"task ask", askHarness, askAction, true},
		{"ask first", askHarness, func(t *testing.T) action.Action {
			return askActionWith(t, func(s *route.AskSpec) { s.AskFirst = true })
		}, true},
		{"project chat", askHarness, func(t *testing.T) action.Action { return askActionWith(t, chatSpec) }, true},
		{"planning request", func(rt *fakeRuntime) *harness { h, _ := planHarness(rt); return h },
			func(t *testing.T) action.Action { return planAction(t, "plan it") }, true},
		{"global chat", func(rt *fakeRuntime) *harness { return globalHarness(readySession(), rt) },
			func(t *testing.T) action.Action { return chatAction(t, globalID, "hello", taskedValue) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
			h := c.h(rt)
			h.ex.Tokens = keys
			if err := h.ex.Execute(context.Background(), c.a(t)); err != nil {
				t.Fatal(err)
			}
			if len(rt.requests) != 2 || rt.requests[1].Type != reqMessage {
				t.Fatalf("requests %+v, want the subscription and one message", rt.requests)
			}
			text := rt.requests[1].Text
			if strings.Contains(text, tokenScheme) {
				t.Errorf("message %q holds a token", text)
			}
			if got := strings.Contains(text, "\nRead it with the gordon MCP tools (task_id 2077); the Session's "+
				"hook hands this ask's token to the gordon server.\n"); got != c.tokenLine {
				t.Errorf("message %q: token line %v, want %v", text, got, c.tokenLine)
			}
		})
	}
}

// askHarness is a harness on a ready Session.
func askHarness(rt *fakeRuntime) *harness { return newHarness(readySession(), rt) }
