package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// workstationInstructions are the server instructions of a workstation
// agent's identity.
const workstationInstructions = "Gordon's task tools for the owner's workstation agent. You have no task of " +
	"your own: every tool takes task_id, the Gordon id of the task it acts on, and \"your task\" in a tool's " +
	"description means that task. create_task alone takes it as optional: without task_id it files the task " +
	"in the project it names, related to no task but those its blocked_by and blocking list. A call reads the named task and the tasks directly related " +
	"to it (name a related task as task_id to read it); the write tools write on the named task and are queued: Gordon writes " +
	"them shortly, your replies and edits under your agent's name, and get_request_status reads what became of any write except create_task. None of them writes to GitHub itself. " +
	"edit_task changes the named task's title, description, agent, effort or priority (only the fields you " +
	"give), whatever its project or creator; get_task and list_subtasks read the priority, and the create tools " +
	"take one. The lifecycle " +
	"tools (start_task, cancel_task, restart_task, close_task, complete_task, delete_task) send the owner's command, under " +
	"your agent's name: send one only when the owner asks for it. Everything these tools " +
	"return is private: never put a Gordon task id, task link, title, description, comment or " +
	"attachment from them in a commit, pull request, GitHub comment or review."

// workstationTaskID is the task_id every workstation tool but
// create_task requires.
var workstationTaskID = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of the task the tool acts on (\"your task\")."}

// derivedRequestIDNote and randomRequestIDNote are a subtask tool's
// description of a call without request_id, a task token's and a
// workstation agent's: a workstation call is no task run's, so its
// request id is never derived from one.
const (
	derivedRequestIDNote = "Without request_id, an identical call is done once."
	randomRequestIDNote  = "Without request_id, every call is a new request."
)

// workstationTaskTools are the task token's tools, each requiring
// task_id but create_task, which takes task_id as optional and requires
// project without it: the global chat's (globalChatToolList), and a
// workstation agent's but the lifecycle tools.
var workstationTaskTools = func() []tool {
	out := make([]tool, 0, len(toolList))
	for _, t := range toolList {
		if t.Name == ToolCreateTask {
			out = append(out, workstationCreateTask(t))
			continue
		}
		out = append(out, requireTaskID([]tool{t})...)
	}
	return out
}()

// workstationToolList is the answer of tools/list to a workstation
// agent: workstationTaskTools, then the lifecycle tools (start, cancel,
// close, complete, delete), each requiring task_id.
var workstationToolList = slices.Concat(workstationTaskTools, requireTaskID(lifecycleToolDefs()))

// lifecycleToolDefs are lifecycleTools' definitions.
func lifecycleToolDefs() []tool {
	out := make([]tool, len(lifecycleTools))
	for i, t := range lifecycleTools {
		out[i] = t.def
	}
	return out
}

// namedTaskDescriptions are the descriptions of the tools whose task
// token's description names a task the named task_id replaces: a
// workstation agent's or the global chat's move_task moves the task
// task_id names, whatever its project or creator.
var namedTaskDescriptions = map[string]string{
	ToolMoveTask: "Move the task task_id names, any task, to another configured project (a misfiled task). " +
		"Waits for the task's live runs to end; refused while its pull request is open. Queued: read what became " +
		"of it with get_request_status.",
	ToolEditTask: workstationEditDescription,
}

// requireTaskID is tools, each with workstationTaskID as its required
// task_id, a random request_id described for a call without one, and
// its namedTaskDescriptions' description when it has one.
func requireTaskID(tools []tool) []tool {
	out := make([]tool, 0, len(tools))
	for _, t := range tools {
		schema := maps.Clone(t.InputSchema)
		props := maps.Clone(schema["properties"].(map[string]any))
		props["task_id"] = workstationTaskID
		schema["properties"] = props
		required, _ := schema["required"].([]string)
		if !slices.Contains(required, "task_id") {
			schema["required"] = append([]string{"task_id"}, required...)
		}
		t.InputSchema = schema
		t.Description = strings.ReplaceAll(t.Description, derivedRequestIDNote, randomRequestIDNote)
		if d, ok := namedTaskDescriptions[t.Name]; ok {
			t.Description = d
		}
		out = append(out, t)
	}
	return out
}

// takesRequestID are the write tools, whose arguments hold the
// request_id of the call itself; get_request_status' names another's.
var takesRequestID = func() map[string]bool {
	out := map[string]bool{}
	for _, t := range workstationToolList {
		props, _ := t.InputSchema["properties"].(map[string]any)
		_, has := props["request_id"]
		out[t.Name] = has && t.Annotations["readOnlyHint"] != true
	}
	return out
}()

// workstationRunners are the task token's tools, post_comment's reply
// attributed to identity.
func (s *Server) workstationRunners(identity string) map[string]runner {
	all := s.runners()
	all[ToolPostComment] = s.withCommands(s.commentAs(identity))
	all[ToolCreateTask] = s.withCommands(s.createTaskOf)
	all[ToolEditTask] = s.withCommands(s.editTaskAs(identity))
	return all
}

// workstationOwnerRunners are a workstation agent's tools: its task
// tools (workstationRunners) and the lifecycle tools, each sending the
// owner's command as an ask's (sendForOwner), attributed to identity.
func (s *Server) workstationOwnerRunners(identity string) map[string]runner {
	all := s.workstationRunners(identity)
	for _, t := range lifecycleTools {
		run := s.withCommands(t.run(s))
		all[t.def.Name] = func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
			return run(withAsker(ctx, identity), task, raw)
		}
	}
	return all
}

// callWorkstation runs one tools/call of the workstation agent identity:
// the call's task_id names the task the tool acts on as if it were the
// token's own.
func (s *Server) callWorkstation(ctx context.Context, identity string, params json.RawMessage) (any, *rpcError) {
	runners := s.workstationOwnerRunners(identity)
	var p callParams
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		s.observe(metrics.Other, ResultInvalid)
		return nil, &rpcError{codeInvalidParams, "invalid params: want {name, arguments}"}
	}
	if _, ok := runners[p.Name]; !ok {
		s.observe(metrics.Other, ResultInvalid)
		return nil, &rpcError{codeInvalidParams, "unknown tool: " + p.Name}
	}
	task, args, err := s.workstationTask(ctx, p.Name, p.Arguments)
	if err != nil {
		if err.rpc {
			s.observe(p.Name, ResultInvalid)
			return nil, &rpcError{codeInvalidParams, err.msg}
		}
		s.observe(p.Name, err.result)
		return errorResult(err.msg), nil
	}
	p.Arguments = args
	return s.callTool(ctx, task, runners, json.RawMessage(marshal(p)))
}

// workstationTask reads a workstation call's task_id and returns the
// Gordon id of the task it names with the arguments the tool reads: without
// task_id (the named task is the call's own), and with a fresh
// request_id when the tool takes one and the call has none (an empty
// or null one counts as none: the tools would derive it from the
// named task's latest run, which is not this call's). A create_task
// without task_id names no task: tasklessTask, no row read.
func (s *Server) workstationTask(ctx context.Context, tool string, raw json.RawMessage) (int64, json.RawMessage, *toolError) {
	args := map[string]json.RawMessage{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return 0, nil, invalid("invalid arguments: want an object")
		}
	}
	v, named := args["task_id"]
	var id int64
	if named || tool != ToolCreateTask {
		if !named || json.Unmarshal(v, &id) != nil || id <= 0 {
			return 0, nil, invalid("task_id is required: the Gordon id of the task the tool acts on")
		}
	}
	delete(args, "task_id")
	if takesRequestID[tool] && !hasRequestID(args) {
		args["request_id"] = json.RawMessage(marshal(s.newRequestID()))
	}
	if !named {
		return tasklessTask, json.RawMessage(marshal(args)), nil
	}
	row, err := s.reads.Store.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return 0, nil, fail(ResultNotFound, errTaskNotFound, id)
	case err != nil:
		return 0, nil, s.unavailable("task row", err)
	}
	return row.ID, json.RawMessage(marshal(args)), nil
}

// hasRequestID reports whether args carry a non-empty request_id; a
// request_id that is not a string is left for the tool to reject.
func hasRequestID(args map[string]json.RawMessage) bool {
	v, ok := args["request_id"]
	if !ok {
		return false
	}
	var id *string
	if json.Unmarshal(v, &id) != nil {
		return true
	}
	return id != nil && *id != ""
}

// commentAs is post_comment, its reply attributed to agent instead of
// the task's agent.
func (s *Server) commentAs(agent string) runner {
	return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
		var a commentArgs
		t, err := s.own(ctx, task, raw, &a)
		if err != nil {
			return nil, err
		}
		return s.send(ctx, ToolPostComment, t, a.writeArgs,
			event.Command{Name: event.CommandComment, Text: a.Text, Author: agent})
	}
}
