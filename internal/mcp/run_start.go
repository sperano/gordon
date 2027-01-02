package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// runStartTaskIDProperty is a run's start_task task_id: required, a task
// directly related to the token's own task (the tasks it filed among
// them), never the own task itself.
var runStartTaskIDProperty = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of the task to start: one directly related to your task (a task you filed with " +
		"create_task, a subtask of yours the owner approved), never your own task."}

// runStartTool is a task token's start_task: the owner's Start command,
// sent by the run when the owner's message asks it to start a task.
var runStartTool = writeTool(ToolStartTask, "Start task", "Start a task the owner's message asks you to "+
	"start, typically one you just filed (create_task) or a subtask of yours the owner approved: send it only "+
	"when the owner asks for that start, never on your own initiative. task_id must name a task directly "+
	"related to yours, never your own task. agent is assigned when the task has none. Gordon decides it as the "+
	"owner's Start from the task's fresh state, with the same refusals and limits: a done task (task-done), one "+
	"already started (in-progress), one whose project's start rules refuse it, and an agent's subtask the "+
	"owner has not approved (proposal-not-approved: only the owner's go approves a proposal) are refused; one "+
	"waiting for its blockers is queued until they are done. It is recorded under your agent's name, not the "+
	"owner's, and one that does nothing gets a notice with its reason in that task's transcript; "+
	"get_request_status (tool start_task, that task's task_id) reads what became of it."+archivedNote,
	map[string]any{"task_id": runStartTaskIDProperty, "agent": startAgentProperty}, "task_id")

// runToolList is the answer of tools/list to a task token: toolList,
// then start_task.
var runToolList = append(slices.Clone(toolList), runStartTool)

// errStartOwnTask refuses a run's start of its own task, which is
// running already.
const errStartOwnTask = "start_task starts another task, never your own: yours is already running"

// runRunners are a task token's tools: runners and start_task.
func (s *Server) runRunners() map[string]runner {
	all := s.runners()
	all[ToolStartTask] = s.withCommands(s.runStartTask)
	return all
}

// runStartTask sends the owner's Start command on the task task_id
// names, in the token's scope (directly related to its own task, never
// the own task), as an ask's row attributed to the run's agent
// (runAgent), so Gordon decides it as the owner's Start and its
// transcript names the run, not the owner.
func (s *Server) runStartTask(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a startArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := a.writeArgs.check(); err != nil {
		return nil, err
	}
	switch {
	case a.TaskID <= 0:
		return nil, invalid("task_id is required: the Gordon id of the task to start")
	case a.TaskID == own:
		return nil, fail(ResultRefused, errStartOwnTask)
	}
	agent, terr := s.runAgent(ctx, own)
	if terr != nil {
		return nil, terr
	}
	t, terr := s.target(ctx, own, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	return s.sendForOwnerTo(withAsker(ctx, agent), ToolStartTask, t, a.writeArgs,
		event.Command{Name: event.CommandStart, Agent: a.Agent})
}

// runAgent is the agent a run of task own is recorded as: the task's
// agent, else notice.UnnamedAgent when it names none. A task without a
// Gordon row yet is not found, as target answers it.
func (s *Server) runAgent(ctx context.Context, own int64) (string, *toolError) {
	row, err := s.reads.Store.TaskByID(ctx, own)
	if errors.Is(err, store.ErrNoTask) {
		return "", fail(ResultNotFound, errNoOwnRow)
	}
	if err != nil {
		return "", s.unavailable("task row", err)
	}
	if event.ValidAgent(row.Agent) {
		return row.Agent, nil
	}
	return notice.UnnamedAgent, nil
}
