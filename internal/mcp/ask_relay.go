package mcp

import (
	"encoding/json"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// ToolSendDo is the ask-only tool that relays the owner's do message, as
// the web app's sendMessage in do mode: the run of a task the owner tells
// the ask to go ahead on.
const ToolSendDo = "send_do"

// argInstruction is the relay tools' instruction argument, which a
// refusal names.
const argInstruction = "instruction"

// relayArgs are send_do's arguments: the owner's
// instruction in the ask's words, which becomes the command's text.
type relayArgs struct {
	lifecycleArgs
	Instruction string `json:"instruction"`
}

// relayDecoder decodes a relay tool's call into command name with its
// instruction as the text; a blank or oversized instruction is refused
// here, named as the tool's argument, with the bounds the command's
// Validate holds the web app's message to.
func relayDecoder(name event.CommandName) func(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	return func(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
		var a relayArgs
		if err := decodeArgs(raw, &a); err != nil {
			return lifecycleArgs{}, event.Command{}, err
		}
		if err := event.CheckText(argInstruction, a.Instruction, event.MaxAskText); err != nil {
			return lifecycleArgs{}, event.Command{}, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
		}
		return a.lifecycleArgs, event.Command{Name: name, Text: a.Instruction}, nil
	}
}

// instructionProperty is the relay tools' instruction, bounded as the
// web app's message (event.MaxAskText).
var instructionProperty = map[string]any{"type": "string", "minLength": 1, "maxLength": event.MaxAskText,
	"description": "The owner's instruction, in your words (Markdown): what the owner's message asks the task's " +
		"agent to do, faithful to it, adding nothing it does not say."}

// relayNote is what the relay tools' descriptions say of the
// instruction: whose words it is, and how the run reads it.
const relayNote = " instruction is the owner's instruction in your words. Gordon records it as yours, relaying " +
	"the owner (your agent, ref ask-for-owner/message/<id>), never as text the owner typed, and the run reads it " +
	"so, pointed at the owner's own message. A run already answering the task takes it when it asks for its " +
	"messages; otherwise it queues, and retract takes it back until it starts. Gordon refuses it on a task with " +
	"the no-agent label or no agent."

// relayTools are the relay tools, in askToolList's order.
var relayTools = []askOwnerTool{
	fieldTool(ToolSendDo, "Send do", "For the owner: send the owner's do message on the task, as the web app's "+
		"reply box in do mode, so that its agent runs a follow-up: the way to resume a task that has already run "+
		"(waiting on the owner, in review) when the owner says go ahead, where start_task is refused (in-progress). "+
		"Gordon decides it as a /gordon comment: on a task started or whose pull request is open, a follow-up of its "+
		"work on its branch; on a task not started, its start (the implementation run, which reads the message in "+
		"the transcript as part of the spec); on a done or won't-do task, refused: ask, or file a new task."+
		relayNote+archivedNote+ownerCommandNote,
		map[string]any{"instruction": instructionProperty}, []string{"instruction"}, relayDecoder(event.CommandDo)),
}
