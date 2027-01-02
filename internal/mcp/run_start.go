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
// the token's own task filed (create_task) or a subtask of it
// (runStartable), never the own task itself.
var runStartTaskIDProperty = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of the task to start: a task your task's runs filed with create_task, or a " +
		"subtask of your task, never your own task."}

// runStartTool is a task token's start_task: the owner's Start command,
// sent by the run when the owner's message asks it to start a task.
var runStartTool = writeTool(ToolStartTask, "Start task", "Start a task the owner's message asks you to "+
	"start, one you filed (create_task) or a subtask of yours the owner approved: send it only "+
	"when the owner asks for that start, never on your own initiative. task_id must name a task your task's "+
	"runs filed with create_task or a subtask of your task: its parent, the tasks it blocks or is blocked by "+
	"and any other related task are refused, and so is your own task. agent is assigned when the task has none. Gordon decides it as the "+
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

// errStartUnfiled refuses a run's start of a related task its task
// neither filed nor has as a subtask: its parent, a blocker, a task it
// blocks, a task someone else filed.
const errStartUnfiled = "task %d is neither a task your task filed (create_task) nor a subtask of it: " +
	"start_task starts only those"

// runRunners are a task token's tools: runners and start_task.
func (s *Server) runRunners() map[string]runner {
	all := s.runners()
	all[ToolStartTask] = s.withCommands(s.runStartTask)
	return all
}

// runStartTask sends the owner's Start command on the task task_id
// names, one the token's own task filed or a subtask of it
// (runStartable), never the own task, as an ask's row attributed to the run's agent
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
	if terr := s.runStartable(ctx, own, t); terr != nil {
		return nil, terr
	}
	return s.sendForOwnerTo(withAsker(ctx, agent), ToolStartTask, t, a.writeArgs,
		event.Command{Name: event.CommandStart, Agent: a.Agent})
}

// runStartable refuses t, a task related to task own, unless it is a
// subtask of own or a task own's agents filed (create_task): a run
// starts only the work it split off or filed, never its parent, its
// blockers or another related task on its own say.
func (s *Server) runStartable(ctx context.Context, own int64, t scoped) *toolError {
	if t.Kind == store.RelatedSubtask {
		return nil
	}
	key, err := s.reads.Store.TaskCreateKey(ctx, t.ID)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return fail(ResultNotFound, errTaskNotFound, t.ID)
	case err != nil:
		return s.unavailable("task row", err)
	case store.FiledByAgentsOf(key, ToolCreateTask, own):
		return nil
	}
	return fail(ResultRefused, errStartUnfiled, t.ID)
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
