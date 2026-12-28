package mcp

import (
	"context"
	"encoding/json"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// The ask-only tools that send the owner's go and no-go on an agent's
// proposed subtasks (event.OwnerSubtaskCommands), as the web app's
// approveSubtasks and rejectSubtasks. No run's token lists them: an
// agent never approves its own proposals. An archived parent's proposals
// are decided too: its subtasks are live tasks.
const (
	ToolApproveSubtasks = "approve_subtasks"
	ToolRejectSubtasks  = "reject_subtasks"
)

// decideArgs are a proposal tool's arguments: the parent (task_id) and
// the Gordon ids of the proposed subtasks it decides, omitted (nil) for
// every proposal of it still waiting (null too); an empty list is
// refused.
type decideArgs struct {
	lifecycleArgs
	SubtaskIDs []int64 `json:"subtask_ids"`
}

// approveArgs are approve_subtasks' arguments: a proposal tool's, and
// whether the go also starts the parent's chain (event.Command.Start).
type approveArgs struct {
	decideArgs
	Start bool `json:"start"`
}

// startProperty is approve_subtasks' start.
var startProperty = map[string]any{"type": "boolean",
	"description": "true: the same command also starts the parent's chain, so the approved subtasks run in " +
		"their blocked_by order; omitted or false: only the go."}

// Refusals of a proposal tool, before anything is stored.
const (
	errNoProposals  = "task %d has no proposed subtask waiting for the owner's go (" + route.ReasonNoProposals + ")"
	errNotProposal  = "task %d is no agent's proposed subtask of task %d"
	errNoSubtaskIDs = "subtask_ids is empty: name at least one subtask, or omit it to decide every proposal " +
		"still waiting"
	errTooManyWaiting = "task %d has %d proposed subtasks waiting for the owner's go, more than one call " +
		"decides (%d): name them in subtask_ids"
)

// subtaskIDsProperty is a proposal tool's subtask_ids.
var subtaskIDsProperty = map[string]any{"type": "array", "minItems": 1, "maxItems": event.MaxProposalsPerCommand,
	"items": map[string]any{"type": "integer", "minimum": 1},
	"description": "Gordon ids of the task's proposed subtasks to decide (list_subtasks); omitted: every proposal " +
		"of the task still waiting for the owner's go."}

// proposalTool is the ask-only tool name sending command on the
// proposals of the task task_id names.
func proposalTool(name, title, description string, destructive bool, command event.CommandName) askOwnerTool {
	props := map[string]any{"task_id": parentTaskIDProperty, "subtask_ids": subtaskIDsProperty}
	if command == event.CommandApproveSubtasks {
		props["start"] = startProperty
	}
	def := writeTool(name, title, description, props)
	def.Annotations["destructiveHint"] = destructive
	return askOwnerTool{def: def, run: func(s *Server) runner {
		return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
			return s.decideProposals(ctx, name, task, raw, command)
		}
	}}
}

// parentTaskIDProperty is a proposal tool's task_id: the parent whose
// proposals it decides.
var parentTaskIDProperty = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of the task whose agent proposed the subtasks (their parent): any task; " +
		"omitted: the asked task."}

// decideProposals sends command, the owner's go or no-go, on the
// proposals of the task task_id names: the ones subtask_ids names, each
// a proposed subtask of it, or every one still waiting; a go with start
// also starts its chain (only approve_subtasks takes start).
func (s *Server) decideProposals(ctx context.Context, tool string, task int64, raw json.RawMessage,
	command event.CommandName) (any, *toolError) {
	var a approveArgs
	var into any = &a.decideArgs
	if command == event.CommandApproveSubtasks {
		into = &a
	}
	if err := decodeArgs(raw, into); err != nil {
		return nil, err
	}
	if err := a.writeArgs.check(); err != nil {
		return nil, err
	}
	if askerOf(ctx) == "" {
		return nil, fail(ResultRefused, errNotAsk)
	}
	if a.SubtaskIDs != nil && len(a.SubtaskIDs) == 0 {
		return nil, fail(ResultRefused, errNoSubtaskIDs)
	}
	t, terr := s.target(ctx, task, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	ids, terr := s.proposalIDs(ctx, t, a.SubtaskIDs)
	if terr != nil {
		return nil, terr
	}
	return s.sendForOwnerTo(ctx, tool, t, a.writeArgs, event.Command{Name: command, Proposals: ids, Start: a.Start})
}

// proposalIDs are the proposal ids of t's subtasks named (Gordon ids),
// each one of t's agent's proposals whose task exists; none named: every
// proposal of t still waiting, refused when there is none or more than
// one command names (event.MaxProposalsPerCommand).
func (s *Server) proposalIDs(ctx context.Context, t scoped, subtasks []int64) ([]int64, *toolError) {
	var have route.AgentSubtasks
	if s.reads.Subtasks != nil {
		var err error
		if have, err = s.reads.Subtasks.AgentSubtasksOf(ctx, t.Row.ID); err != nil {
			return nil, s.unavailable("agent subtasks", err)
		}
	}
	var ids []int64
	if subtasks == nil {
		for _, p := range have.Waiting() {
			ids = append(ids, p.ID)
		}
		switch {
		case len(ids) == 0:
			return nil, fail(ResultRefused, errNoProposals, t.ID)
		case len(ids) > event.MaxProposalsPerCommand:
			return nil, fail(ResultRefused, errTooManyWaiting, t.ID, len(ids), event.MaxProposalsPerCommand)
		}
		return ids, nil
	}
	for _, id := range subtasks {
		p, ok := proposalOfTask(have, id)
		if !ok {
			return nil, fail(ResultRefused, errNotProposal, id, t.ID)
		}
		ids = append(ids, p)
	}
	return ids, nil
}

// proposalOfTask is the id of have's proposal whose task is Gordon task
// id.
func proposalOfTask(have route.AgentSubtasks, id int64) (int64, bool) {
	for _, p := range have.Proposals() {
		if id > 0 && p.TaskID == id {
			return p.ID, true
		}
	}
	return 0, false
}

// proposalTools are the proposal tools, in askToolList's order.
var proposalTools = []askOwnerTool{
	proposalTool(ToolApproveSubtasks, "Approve subtasks", "For the owner: the owner's go for subtasks an "+
		"agent proposed under the task (their parent), as the web app's approveSubtasks: those subtask_ids names, "+
		"or every one still waiting. An approved subtask starts as its parent's chain starts it, or with "+
		"start_task; an archived parent's chain starts none, so start one of its approved subtasks with "+
		"start_task. With start true, the same command also starts the parent's chain, so the approved "+
		"subtasks run in their blocked_by order (a parent that is no chain parent, or a chain under way, starts "+
		"them on the go): Gordon refuses it whole, approving nothing, where it refuses start_task on the parent "+
		"(task-done, task-archived, run-active, in-progress, no-agent-assignee). Gordon refuses it with no "+
		"proposal waiting (no-proposals); proposals decided already are "+
		"unchanged (proposals-decided). An archived parent is decided too."+ownerCommandNote,
		false, event.CommandApproveSubtasks),
	proposalTool(ToolRejectSubtasks, "Reject subtasks", "For the owner: the owner's no-go for subtasks an "+
		"agent proposed under the task (their parent), as the web app's rejectSubtasks: those subtask_ids names, "+
		"or every one still waiting. A rejected subtask is closed as won't do and never starts. Gordon refuses "+
		"it with no proposal waiting (no-proposals); proposals decided already are unchanged "+
		"(proposals-decided). An archived parent is decided too."+ownerCommandNote,
		true, event.CommandRejectSubtasks),
}
