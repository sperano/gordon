package asklane

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/session"
	"github.com/sperano/gordon/internal/store"
)

// markDelivered records that ask q is delivered to its Session
// (store.Store.MarkAskDelivered), just before its message is posted or
// once it is found in the journal: from then until its reply, its token
// is accepted and the Session's ask-token route answers it. A chat to the
// global Session carries no token and is not recorded.
func (e *Executor) markDelivered(ctx context.Context, q ask) error {
	if q.global {
		return nil
	}
	err := e.Store.MarkAskDelivered(ctx, store.AskDelivery{Key: q.key, TaskID: q.spec.Task, Request: q.request,
		Session: q.session, Variant: q.spec.Variant, Planning: q.plan != ""})
	if err != nil {
		return fmt.Errorf("recording ask delivery: %w", err)
	}
	return nil
}

// turnToken is the token of q's turn (AskTokens), "" without Tokens or
// when none can be minted (a planning request's agent that is no agent
// name, a request key that is no command key): the message then names
// none, never a token granting more than the turn's.
func (e *Executor) turnToken(q ask) string {
	if e.Tokens == nil {
		return ""
	}
	token, err := e.Tokens.MintTurn(mcp.Turn{Task: q.spec.Task, Variant: q.spec.Variant, Request: q.request,
		Planning: q.plan != ""})
	if err != nil {
		return ""
	}
	return token
}

// askHeader opens every ask's message, a project chat's included: the
// Session's UserPromptSubmit hook (Hollingsworth's ask_token.py) reads the
// ask token only after a first line opening `Ask from the owner on Gordon
// task <id> "` (DEPLOYMENT.md "Ask token"). The parenthesis names the
// project and the ask's request key, with which the Session pulls the
// turn's token from the session store's ask-token route; it stays on the
// first line, whose end the hook does not read, since the deployed hook
// reads the second line whole.
const askHeader = "Ask from the owner on Gordon task %d %q (project %s, ask %s)"

// chatHeader follows askHeader in a project chat's message.
const chatHeader = ", sent in the project's chat, about no task in particular: this task is the chat's " +
	"thread, whose earlier turns read_transcript reads"

// conversationLine is the third line of a task's ask (not a project
// chat's) carrying a token: the task's Claude Code session id
// (session.ID), under which the Session runs the turn in the task's own
// conversation, resumed from and uploaded to Gordon's session store with
// the ask token (DEPLOYMENT.md "Ask conversations").
const conversationLine = "This task's conversation is Claude Code session %s, which its runs resume too."

// askFirstPrompt follows the header of an ask-first task's first ask
// (route.AskSpec.AskFirst): the owner wrote the text that follows to
// create the task, and the Session answers it or proposes a plan as
// subtasks the owner approves, never deciding anything itself.
const askFirstPrompt = "The owner created this task from the text below and asked you first. If it is a question, " +
	"answer it. If it asks for work, propose an implementation plan: file it as proposed subtasks of this task " +
	"with create_subtasks, each with its agent (pick from list_agents), effort, cores and memory, ordered with " +
	"blocked_by, and give your reasoning in your answer. Do not approve, reject or start anything and do not " +
	"close the task: the owner approves and starts the plan, rejects it, or replies to revise it."

// Message is what the Session receives for an ask: the task it is about,
// by its Gordon id gordonID (the task_id of Gordon's MCP tools), the
// ask's request key request, the turn's token that reads it (when there
// is one), the task's conversation (with
// a token), an ask-first task's first ask its instructions
// (askFirstPrompt), a planning request its own (route.PlanText), then the
// owner's text.
//
// A project chat's ask (spec.Chat) is about no task: its header goes on to
// say so, naming the chat task as the thread that holds the earlier turns,
// and it names no conversation (the chat keeps the Session's shared one).
// It still opens like every ask's (askHeader): the Session's hook hands the
// token to its gordon MCP server only from a first line opening so.
func Message(spec route.AskSpec, gordonID int64, request, token string) string {
	header := fmt.Sprintf(askHeader, gordonID, spec.Title, spec.Project, request)
	if spec.Chat {
		header += chatHeader
	}
	text := spec.Text
	switch {
	case spec.PlanRequest != "":
		text = route.PlanText(text)
	case spec.AskFirst:
		text = askFirstPrompt + "\n\n" + text
	}
	if token == "" {
		return header + ":\n\n" + text
	}
	msg := fmt.Sprintf("%s.\nRead it with the gordon MCP tools (task_id %d), with this ask's token as "+
		"`Authorization: Bearer %s`", header, gordonID, token)
	if !spec.Chat {
		msg += "\n" + fmt.Sprintf(conversationLine, session.ID(gordonID))
	}
	return msg + "\n\n" + text
}

// GlobalMessage is what the global Session receives for a chat: the
// global chat task whose thread it is, by its Gordon id gordonID (the
// task_id its MCP tools read the earlier turns with), then the owner's
// text.
func GlobalMessage(gordonID int64, text string) string {
	return fmt.Sprintf("Message from the owner in Gordon's global chat, the thread of Gordon task %d: read its "+
		"earlier turns with the gordon MCP tool read_transcript (task_id %d).\n\n%s", gordonID, gordonID, text)
}
