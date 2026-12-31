package asklane

import (
	"strings"
	"testing"
)

// askFirstWant is the instructions an ask-first task's first ask carries
// between its header lines and the owner's text.
const askFirstWant = "The owner created this task from the text below and asked you first. If it is a question, " +
	"answer it. If it asks for work, propose an implementation plan: file it as proposed subtasks of this task " +
	"with create_subtasks, each with its agent (pick from list_agents), effort, cores and memory, ordered with " +
	"blocked_by, and give your reasoning in your answer. Do not approve, reject or start anything and do not " +
	"close the task: the owner approves and starts the plan, rejects it, or replies to revise it."

// TestAskFirstMessage: an ask-first ask (AskSpec.AskFirst) puts the
// answer-or-plan instructions before the owner's text, after the header
// lines the Session's hook reads, with or without a token.
func TestAskFirstMessage(t *testing.T) {
	s := spec
	s.AskFirst = true
	for _, c := range []struct {
		name  string
		token bool
		want  string
	}{
		{"without a token", false, "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):\n\n" +
			askFirstWant + "\n\n" + spec.Text},
		{"with a token", true, "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1).\n" +
			"Read it with the gordon MCP tools (task_id 2077); the Session's hook hands this ask's token to the gordon server.\n" +
			"This task's conversation is Claude Code session " + task2077Session + ", which its runs resume too.\n\n" +
			askFirstWant + "\n\n" + spec.Text},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Message(s, 2077, "k1", c.token); got != c.want {
				t.Errorf("Message = %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestAskMessageWithoutAskFirst: any other ask carries no instructions.
func TestAskMessageWithoutAskFirst(t *testing.T) {
	if got := Message(spec, 2077, "k1", true); strings.Contains(got, "asked you first") {
		t.Errorf("Message = %q, want no ask-first instructions", got)
	}
}
