package asklane

import (
	"context"
	"testing"

	"github.com/sperano/gordon/internal/route"
)

// TestProjectChatMessage: a project chat's ask (AskSpec.Chat) is posted
// as a message in the project's chat, about no task, naming the chat
// task whose thread holds the earlier turns; with Tokens, the ask token
// follows as on any ask.
func TestProjectChatMessage(t *testing.T) {
	chat := func(s *route.AskSpec) { s.Chat = true }
	for _, c := range []struct {
		name   string
		tokens bool
		want   string
	}{
		{"without a token", false, "Message from the owner in project gordon's chat, about no task in particular: " +
			"the thread of Gordon task 2077, whose earlier turns read_transcript reads:\n\n/clear why?"},
		{"with its token", true, "Message from the owner in project gordon's chat, about no task in particular: " +
			"the thread of Gordon task 2077, whose earlier turns read_transcript reads.\n" +
			"Read it with the gordon MCP tools (task_id 2077), with this ask's token as `Authorization: Bearer " +
			"tok-2077-claude-opus`\n\n/clear why?"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
			h := newHarness(readySession(), rt)
			if c.tokens {
				h.ex.Tokens = &fakeTokens{}
			}
			if err := h.ex.Execute(context.Background(), askActionWith(t, chat)); err != nil {
				t.Fatal(err)
			}
			if len(rt.requests) != 2 || rt.requests[1].Text != c.want {
				t.Fatalf("requests %+v\nwant text %q", rt.requests, c.want)
			}
			expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
		})
	}
}
