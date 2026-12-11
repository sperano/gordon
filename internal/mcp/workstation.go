package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// IdentityWorkstation is the one identity of every local agent (Claude
// Code, Codex, OpenCode on the owner's machine): a session that starts
// before it knows its task names one on every call (task_id, required),
// and reaches any task.
const IdentityWorkstation = "workstation"

// workstationToolNames are a workstation token's tools, in Tools order:
// the task tools but list_post_merge_steps, wait_for_subtasks and
// move_task.
var workstationToolNames = []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks,
	ToolListAttachments, ToolGetAttachment, ToolSetPostMergeSteps, ToolPostComment, ToolCreateSubtask,
	ToolSetRelation, ToolSetFlag, ToolCreateSubtasks}

// workstationTaskID is the task_id every workstation tool requires.
var workstationTaskID = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon task id of the task to read or write: any task."}

// workstationToolList is the answer of tools/list to a workstation
// token: its tools, each requiring task_id and described for it.
var workstationToolList = func() []tool {
	var out []tool
	for _, t := range toolList {
		if slices.Contains(workstationToolNames, t.Name) {
			out = append(out, describeForWorkstation(requireTaskID(t)))
		}
	}
	return out
}()

// workstationScopeNote starts every workstation tool's description: the
// task token's "your task" is the task named.
const workstationScopeNote = "Acts on the task task_id names, any task: \"your task\" below means it. "

// workstationDescriptions replace the task token's descriptions that
// limit what a call sees to tasks related to the token's own: a
// workstation call sees every relation of the task named.
var workstationDescriptions = map[string]string{
	ToolListRelations: "Every task related to the task named: parent, subtask, blocked_by, blocking, related, " +
		"each with its status.",
	ToolListSubtasks: "The task named's subtasks with their status, mode and agent.",
}

// describeForWorkstation is t with its workstation description.
func describeForWorkstation(t tool) tool {
	if d, ok := workstationDescriptions[t.Name]; ok {
		t.Description = d
	}
	t.Description = workstationScopeNote + t.Description
	return t
}

// requireTaskID is t taking the workstation's required task_id; t's
// own schema is left as it is.
func requireTaskID(t tool) tool {
	schema := maps.Clone(t.InputSchema)
	props := maps.Clone(schema["properties"].(map[string]any))
	props["task_id"] = workstationTaskID
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append([]string{"task_id"}, required...)
	t.InputSchema = schema
	return t
}

// workstationInstructions are the server instructions of a workstation
// token.
const workstationInstructions = "Gordon's task tools for a local agent. Every tool takes task_id (a Gordon task " +
	"id, required): it reads or writes that task, whichever it is, and \"your task\" in a tool's description " +
	"means it. The write tools (post_comment, create_subtasks, create_subtask, set_relation, set_flag) act on the " +
	"task named and are queued: Gordon writes them shortly; a reply is marked as coming from workstation. " +
	"set_post_merge_steps stores the named task's steps at once, replacing those declared, and is not counted " +
	"toward the write limits; it is refused when the task's agent declared the steps it would replace. None of them writes to GitHub. Everything these tools return is private: never put a Gordon or Vikunja task id, task link, title, " +
	"description, comment or attachment from them in a commit, pull request, GitHub comment or review."

// workstationRunners are a workstation token's tools: each resolves
// its task_id, then runs the task token's tool on that task.
func (s *Server) workstationRunners() map[string]runner {
	all := s.runners()
	out := make(map[string]runner, len(workstationToolNames))
	for _, name := range workstationToolNames {
		out[name] = s.onNamedTask(all[name], !slices.Contains(askToolNames, name))
	}
	return out
}

// pinKey is the context key of the task a workstation call named.
type pinKey struct{}

// pinned is the task a workstation call named, if the call is one.
func pinned(ctx context.Context) (scoped, bool) {
	t, ok := ctx.Value(pinKey{}).(scoped)
	return t, ok
}

// onNamedTask runs r on the task the call's task_id names: target
// answers that task, with every relation of it in scope, and the
// arguments r reads are the call's without task_id. A write (r writes)
// on a task with no Vikunja task is refused: commands and steps name
// their task by its Vikunja id.
func (s *Server) onNamedTask(r runner, writes bool) runner {
	return func(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
		id, rest, terr := splitTaskID(raw)
		if terr != nil {
			return nil, terr
		}
		row, err := s.reads.Store.TaskByID(ctx, id)
		if errors.Is(err, store.ErrNoTask) {
			return nil, fail(ResultNotFound, "task %d not found", id)
		}
		if err != nil {
			return nil, s.unavailable("task row", err)
		}
		if writes && row.VikunjaID == store.NoVikunjaID {
			return nil, fail(ResultRefused, "task %d has no Vikunja task: writes to it are not supported yet", id)
		}
		return r(context.WithValue(ctx, pinKey{}, scoped{ID: id, Row: row}), row.VikunjaID, rest)
	}
}

// splitTaskID takes the required, positive task_id out of a call's
// arguments: the id, and the other arguments.
func splitTaskID(raw json.RawMessage) (int64, json.RawMessage, *toolError) {
	var args map[string]json.RawMessage
	if b := bytes.TrimSpace(raw); len(b) > 0 && !bytes.Equal(b, []byte("null")) {
		if err := json.Unmarshal(b, &args); err != nil {
			return 0, nil, invalid("invalid arguments: %v", err)
		}
	}
	idRaw, ok := args["task_id"]
	if !ok {
		return 0, nil, invalid("task_id is required")
	}
	var id int64
	if err := json.Unmarshal(idRaw, &id); err != nil || id <= 0 {
		return 0, nil, invalid("task_id must be a positive Gordon task id")
	}
	delete(args, "task_id")
	rest, err := json.Marshal(args)
	if err != nil {
		panic(err) // raw JSON values always marshal
	}
	return id, rest, nil
}
