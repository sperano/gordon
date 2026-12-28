package mcp

import (
	"context"
	"encoding/json"

	"github.com/sperano/gordon/internal/event"
)

// The ask-only tools that send the owner's lifecycle commands: start,
// cancel, restart, close, complete and delete, as the web app's
// startTask, cancelTask, restartTask, closeTask, completeTask and
// deleteTask send them.
const (
	ToolStartTask    = "start_task"
	ToolCancelTask   = "cancel_task"
	ToolRestartTask  = "restart_task"
	ToolCloseTask    = "close_task"
	ToolCompleteTask = "complete_task"
	ToolDeleteTask   = "delete_task"
)

// ownerTaskIDProperty is the task_id of an owner's command tool: the
// reads' scope, any task.
var ownerTaskIDProperty = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of any task, in any project; omitted: the asked task."}

// ownerCommandNote ends every lifecycle tool's description: who it is
// for, and where its refusals show.
const ownerCommandNote = " Send it only when the owner's message asks for it: Gordon records it as yours, for the owner. " +
	"Queued: Gordon decides it from the task's fresh state, as the owner's command from the web app; one that " +
	"does nothing gets a notice with its reason in the task's transcript (read_transcript)."

// archivedNote is the lifecycle tools' refusal of an archived task, but
// cancel_task's.
const archivedNote = " An archived task is refused at once."

// lifecycleTool is the ask-only tool name sending command c (its
// arguments aside) on the task task_id names. destructive marks a tool
// that stops, deletes or closes something (restart_task deletes the
// failed Kelos Task).
func lifecycleTool(name, title, description string, destructive bool, props map[string]any,
	command event.CommandName) askOwnerTool {
	all := map[string]any{"task_id": ownerTaskIDProperty}
	for k, v := range props {
		all[k] = v
	}
	def := writeTool(name, title, description, all)
	def.Annotations["destructiveHint"] = destructive
	return askOwnerTool{def: def, run: func(s *Server) runner {
		return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
			var a startArgs
			var into any = &a.lifecycleArgs
			if command == event.CommandStart {
				into = &a
			}
			if err := decodeArgs(raw, into); err != nil {
				return nil, err
			}
			if err := a.writeArgs.check(); err != nil {
				return nil, err
			}
			return s.sendForOwner(ctx, name, task, a.TaskID, a.writeArgs, event.Command{Name: command, Agent: a.Agent})
		}
	}}
}

// lifecycleArgs are a lifecycle tool's arguments.
type lifecycleArgs struct {
	writeArgs
	TaskID int64 `json:"task_id"`
}

// startArgs are start_task's: a lifecycle tool's and the agent; the
// other tools' calls are decoded without it, so they refuse one.
type startArgs struct {
	lifecycleArgs
	Agent string `json:"agent"`
}

// startAgentProperty is start_task's agent, as startTask's.
var startAgentProperty = map[string]any{"type": "string", "maxLength": event.MaxAgentLength,
	"description": "Agent variant assigned when the task has none; omitted: the project's default agent."}

// lifecycleTools are the lifecycle tools, in askToolList's order.
var lifecycleTools = []askOwnerTool{
	lifecycleTool(ToolStartTask, "Start task", "For the owner: start the task (the board's drag to running). "+
		"agent is assigned when the task has none. Gordon refuses a start of a done task, one already started "+
		"(in-progress: a task that has run, waiting on the owner or in review, among them; restart_task restarts its "+
		"latest run when that run failed, send_do resumes it otherwise), "+
		"one whose project's start rules refuse it, and an agent's subtask the owner has not approved "+
		"(proposed or rejected: proposal-not-approved): only the owner's go approves a proposal (the web app, "+
		"or approve_subtasks when the owner's message asks for it); an approved one starts like any task."+archivedNote+
		ownerCommandNote,
		false, map[string]any{"agent": startAgentProperty}, event.CommandStart),
	lifecycleTool(ToolCancelTask, "Cancel task", "For the owner: cancel the task's live runs, or its queued "+
		"start. On an archived task, only a run still live is stopped."+ownerCommandNote,
		true, nil, event.CommandCancel),
	lifecycleTool(ToolRestartTask, "Restart task", "For the owner: restart the task's latest run, which failed "+
		"(its implementation, a follow-up, a triage, or a review, conflict or follow-up run on its pull "+
		"request): Gordon deletes the failed Kelos Task and submits the same run again, a new Kelos Task with the "+
		"same branch, prompt, agent, effort and pull request head, and posts its start notice. Gordon refuses it "+
		"on a task that never ran one (never-ran: start_task starts it), while a run is live (running), when the "+
		"latest run did not fail (not-failed), once the failed run's built Task was pruned (failed-run-pruned), on "+
		"a done or won't-do task (task-done), and as start_task does on an agent's subtask the owner has not "+
		"approved and on a task its project's start rules refuse."+archivedNote+ownerCommandNote,
		true, nil, event.CommandRestart),
	lifecycleTool(ToolCloseTask, "Close task", "For the owner: close the task as won't do (the board's closed "+
		"view asks the outcome first)."+archivedNote+ownerCommandNote, true, nil, event.CommandClose),
	lifecycleTool(ToolCompleteTask, "Complete task", "For the owner: close the task as done (as a merged pull "+
		"request closes it): its live runs cancelled, the task marked done."+archivedNote+ownerCommandNote,
		true, nil, event.CommandComplete),
	lifecycleTool(ToolDeleteTask, "Delete task", "For the owner: delete a task filed by mistake: its live "+
		"runs cancelled, its open agent pull request closed, an open task closed as won't do, and the task "+
		"left out of the board, the list and the inbox. Nothing is erased: its page and transcript stay. A "+
		"task deleted already is unchanged."+archivedNote+ownerCommandNote, true, nil, event.CommandDelete),
}
