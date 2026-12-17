package mcp

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/event"
)

// The ask-only tools that write to the task's thread for the owner: a
// note, as the web app's sendMessage in note mode, and a retract of the
// queued messages, as its retract. The owner's do and plan messages are
// the relay tools' (send_do, send_plan, ask_relay.go): their text becomes
// a run's spec, so it is the owner's instruction in the ask's words,
// recorded as the ask's relay (its agent, the ask's ref) and framed as
// such wherever a run reads it, never as text the owner typed.
const (
	ToolAddNote = "add_note"
	ToolRetract = "retract"
)

// addNoteArgs are add_note's arguments.
type addNoteArgs struct {
	lifecycleArgs
	Text string `json:"text"`
}

// retractArgs are retract's; both ids omitted take back every queued
// message. They are pointers so that an id given as 0, which
// event.Command reads as not set, is refused instead of widening the
// retract to every queued message.
type retractArgs struct {
	lifecycleArgs
	Message *int64 `json:"message"`
	Comment *int64 `json:"comment"`
}

// Refusals of a retract id given but not positive, worded as the
// command's Validate words a negative one.
const (
	msgRetractMessageID = "message must be a positive Gordon message id"
	msgRetractCommentID = "comment must be a positive comment id"
)

// retractID is id's value, 0 when omitted; a given id that is not
// positive is refused with msg.
func retractID(id *int64, msg string) (int64, *toolError) {
	if id == nil {
		return 0, nil
	}
	if *id <= 0 {
		return 0, &toolError{result: ResultInvalid, msg: msg, rpc: true}
	}
	return *id, nil
}

// decodeAddNote is add_note's note; a blank text is refused by the
// command's Validate (text is required).
func decodeAddNote(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a addNoteArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandNote, Text: a.Text}, nil
}

// decodeRetract is retract's command; an id given but not positive is
// refused here, both ids by the command's Validate.
func decodeRetract(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a retractArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	message, err := retractID(a.Message, msgRetractMessageID)
	if err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	comment, err := retractID(a.Comment, msgRetractCommentID)
	if err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandRetract, Message: message, Comment: comment}, nil
}

// positiveIDProperty is an optional positive id described by description.
func positiveIDProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "minimum": 1, "description": description}
}

// messageTools are the thread tools, in askToolList's order.
var messageTools = []askOwnerTool{
	fieldTool(ToolAddNote, "Add note", "For the owner: record the owner's note on the task, text in Markdown. "+
		"It joins the task's transcript as a note, recorded as yours for the owner, and starts nothing: no run, "+
		"no ask, and no model reads it (read_transcript leaves notes out). It is not your answer: your reply is "+
		"the ask's, which Gordon records from your turn's text."+archivedNote+ownerCommandNote,
		map[string]any{"text": map[string]any{"type": "string", "minLength": 1, "maxLength": event.MaxAskText,
			"description": "The note, Markdown, as the owner wants it recorded."}},
		[]string{"text"}, decodeAddNote),
	destructive(fieldTool(ToolRetract, "Retract", "For the owner: take back the task's queued messages "+
		"(do or plan follow-ups not started yet), as the web app's retract: every one, or only the one message "+
		"or comment names. It starts nothing and stops no run already started; with nothing queued, Gordon "+
		"refuses it (nothing-queued)."+archivedNote+ownerCommandNote,
		map[string]any{
			"message": positiveIDProperty("Gordon message id: the number after message/ in the ref of a do or " +
				"plan entry of read_transcript. Omitted with comment: every queued message."),
			"comment": positiveIDProperty("Comment id of a queued /gordon comment, in place of message."),
		}, nil, decodeRetract)),
}

// destructive is t with its definition marked destructive.
func destructive(t askOwnerTool) askOwnerTool {
	t.def.Annotations["destructiveHint"] = true
	return t
}
