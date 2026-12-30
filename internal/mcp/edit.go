package mcp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/event"
)

// ToolEditTask changes typed fields of an existing task.
const ToolEditTask = "edit_task"

// editNote tells the caller what edit_task queued.
const editNote = "Queued: Gordon writes the fields given from the task's fresh state shortly; get_request_status " +
	"reads what became of it (an edit of agent or effort refused while a run of the task is live or its pull " +
	"request is open)."

// editModeIgnoredNote is added to editNote when the call still sent a
// mode: edit_task no longer changes one, so the caller learns it was
// dropped rather than written.
const editModeIgnoredNote = " The mode sent was ignored: edit_task no longer changes a task's mode, and the " +
	"task keeps the one it has."

// editFieldsNote is edit_task's description of what it changes and
// when, every identity's.
const editFieldsNote = "A patch: each field given is set, each omitted stays as it is, and a call with none is " +
	"refused. title, description (Markdown, GitHub flavour; raw HTML is dropped, as create_task's) and priority " +
	"are written whatever the task's state, but an archived task refuses the edit. agent and effort, which a run takes when it starts, are refused " +
	"while an agent run of the task is live (yours included: set them on a subtask, or after your run) or its " +
	"pull request is open, and on a done task. The task's transcript records the edit under your name (your agent's, or global-chat's in the global chat)."

// editProperties are edit_task's fields but task_id.
var editProperties = map[string]any{
	"title": map[string]any{"type": "string", "minLength": 1, "maxLength": event.MaxSubtaskTitle},
	"description": map[string]any{"type": "string", "maxLength": event.MaxSubtaskDescText,
		"description": "The whole new description, Markdown (GitHub flavour); raw HTML is dropped. \"\" empties it."},
	"agent": map[string]any{"type": "string", "maxLength": event.MaxAgentLength,
		"description": "Agent variant the task's next runs take (list_agents)."},
	"effort": map[string]any{"type": "string", "maxLength": event.MaxEffortLength,
		"description": "Effort its next runs take; \"\": none, the agent's own."},
	"priority": editPriorityProperty,
}

// editTaskTool is edit_task for an agent with a task of its own.
var editTaskTool = func() tool {
	props := map[string]any{"task_id": map[string]any{"type": "integer", "minimum": 1,
		"description": "Gordon id of a subtask you created; omitted: your task."}}
	for k, v := range editProperties {
		props[k] = v
	}
	return writeTool(ToolEditTask, "Edit task", "Change typed fields of your task, or of a subtask you created: "+
		"its title, description, agent, effort or priority. "+editFieldsNote, props)
}()

// workstationEditDescription is edit_task's description for a
// workstation agent and the global chat, which edit any task they name.
const workstationEditDescription = "Change typed fields of the task task_id names, any task: its title, " +
	"description, agent, effort or priority. " + editFieldsNote

type editArgs struct {
	writeArgs
	TaskID int64 `json:"task_id"`
	event.CommandEditFields
}

// check refuses a mode none of the allowed ones (the tool no longer
// offers mode, but a call that still sends "do" is tolerated and the
// mode ignored), an edit changing nothing else, and a priority none of
// the allowed ones; the command's validation refuses the rest.
func (a editArgs) check() *toolError {
	e := a.CommandEditFields
	switch {
	case e.Mode != nil && !slices.Contains(event.EditModes, *e.Mode):
		return invalid("mode %q: must be one of %v", *e.Mode, event.EditModes)
	case withoutMode(e).Empty():
		return invalid("edit_task changes at least one of title, description, agent, effort, priority")
	case e.Priority != nil && !slices.Contains(event.TaskPriorities, *e.Priority):
		return invalid("priority %q: must be one of %v", *e.Priority, event.TaskPriorities)
	}
	return a.writeArgs.check()
}

// editTaskAs is edit_task, the edit attributed to author: a workstation
// agent's or the global chat's identity; "" names the token's task's
// agent. A task token edits its own task or a subtask its agent created
// (move_task's scope); an identity, the task its call names.
func (s *Server) editTaskAs(author string) runner {
	return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
		var a editArgs
		t, err := s.own(ctx, task, raw, &a)
		if err != nil {
			return nil, err
		}
		by := author
		if by == "" {
			by = t.Row.Agent
		}
		target := t
		if a.TaskID != 0 && a.TaskID != t.ID {
			if target, err = s.createdSubtask(ctx, t, a.TaskID); err != nil {
				return nil, err
			}
		}
		fields, note := withoutMode(a.CommandEditFields), editNote
		if a.Mode != nil {
			note += editModeIgnoredNote
		}
		return s.sendWith(ctx, ToolEditTask, target, a.writeArgs,
			event.Command{Name: event.CommandEdit, Edit: &fields, Author: by}, note)
	}
}

// withoutMode is e with its mode dropped: edit_task no longer changes a
// task's mode (the owner's setMode does), and ignores a tolerated "do".
func withoutMode(e event.CommandEditFields) event.CommandEditFields {
	e.Mode = nil
	return e
}
