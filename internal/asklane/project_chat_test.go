package asklane

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/route"
)

// chatSpec edits the test ask into a project chat's: the chat task,
// titled `<project> chat`.
func chatSpec(s *route.AskSpec) {
	s.Chat = true
	s.Title = "gordon chat"
}

// TestProjectChatMessage: a project chat's ask (AskSpec.Chat) opens like
// every ask, naming its chat task, then says it was sent in the
// project's chat, about no task, the task being the thread that holds
// the earlier turns; with Tokens, the token line follows as on any ask.
func TestProjectChatMessage(t *testing.T) {
	for _, c := range []struct {
		name   string
		tokens bool
		want   string
	}{
		{"without a token", false, "Ask from the owner on Gordon task 2077 \"gordon chat\" (project gordon, ask k1), sent " +
			"in the project's chat, about no task in particular: this task is the chat's thread, whose earlier " +
			"turns read_transcript reads:\n\n/clear why?"},
		{"with its token", true, "Ask from the owner on Gordon task 2077 \"gordon chat\" (project gordon, ask k1), sent " +
			"in the project's chat, about no task in particular: this task is the chat's thread, whose earlier " +
			"turns read_transcript reads.\n" +
			"Read it with the gordon MCP tools (task_id 2077); the Session's hook hands this ask's token to the gordon server.\n\n/clear why?"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
			h := newHarness(readySession(), rt)
			if c.tokens {
				h.ex.Tokens = &fakeTokens{}
			}
			if err := h.ex.Execute(context.Background(), askActionWith(t, chatSpec)); err != nil {
				t.Fatal(err)
			}
			if len(rt.requests) != 2 || rt.requests[1].Text != c.want {
				t.Fatalf("requests %+v\nwant text %q", rt.requests, c.want)
			}
			expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
		})
	}
}

// The first line the Session's UserPromptSubmit hook (Hollingsworth's
// helm/kelos/scripts/ask_token.py, HEADER) requires before it pulls the
// turn's token for its gordon MCP server, and the token line that follows
// it in a message whose turn has a token: it names the task_id, never the
// token.
var (
	hookHeader    = regexp.MustCompile(`^Ask from the owner on Gordon task (\d+) "`)
	hookTokenLine = regexp.MustCompile(`^Read it with the gordon MCP tools \(task_id (\d+)\); the Session's hook ` +
		`hands this ask's token to the gordon server\.$`)
)

// TestProjectChatNamesNoConversation: a project chat keeps the Session's
// shared conversation, so its message names none; a task's ask names the
// task's, on the line after the token's.
func TestProjectChatNamesNoConversation(t *testing.T) {
	chat := spec
	chatSpec(&chat)
	if got := Message(chat, 2077, "k1", true); strings.Contains(got, "Claude Code session") {
		t.Fatalf("project chat message %q names a conversation", got)
	}
	lines := strings.SplitN(Message(spec, 2077, "k1", true), "\n", 4)
	want := "This task's conversation is Claude Code session " + task2077Session + ", which its runs resume too."
	if len(lines) < 3 || lines[2] != want {
		t.Fatalf("task ask lines %q, want a third line %q", lines, want)
	}
}

// TestAskWithoutATokenNamesNoConversation: without a token the Session
// can reach no session store, so the message names no conversation.
func TestAskWithoutATokenNamesNoConversation(t *testing.T) {
	if got, want := Message(spec, 2077, "k1", false), "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):\n\n"+
		spec.Text; got != want {
		t.Fatalf("Message = %q, want %q", got, want)
	}
}

// TestMessageOpensWithTheTokenLine: a task's ask and a project chat's
// message alike open with the header the Session's hook pulls the token
// for and the token line, naming the same Gordon id.
func TestMessageOpensWithTheTokenLine(t *testing.T) {
	for _, c := range []struct {
		name string
		chat bool
	}{{"task ask", false}, {"project chat", true}} {
		t.Run(c.name, func(t *testing.T) {
			s := spec
			if c.chat {
				chatSpec(&s)
			}
			lines := strings.SplitN(Message(s, 2077, "k1", true), "\n", 3)
			if len(lines) < 2 {
				t.Fatalf("message %q has no second line", lines)
			}
			header := hookHeader.FindStringSubmatch(lines[0])
			tok := hookTokenLine.FindStringSubmatch(lines[1])
			if header == nil || tok == nil {
				t.Fatalf("hook does not read %q", lines[:2])
			}
			if header[1] != "2077" || tok[1] != "2077" {
				t.Errorf("header names task %s, token line task_id %s; want 2077, 2077", header[1], tok[1])
			}
		})
	}
}
