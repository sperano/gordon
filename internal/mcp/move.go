package mcp

import (
	"context"
	"encoding/json"

	"github.com/sperano/gordon/internal/event"
)

// ToolMoveTask moves a task to another configured project.
const ToolMoveTask = "move_task"

// moveQueuedNote tells the caller what move_task queued; moveNote adds
// the pointer to get_request_status for the identities that have it
// (the cluster triage has not: triageMoveNote).
const (
	moveQueuedNote = "Queued: Gordon moves the task from its fresh state once no run of it is live. It refuses " +
		"the move while the task's pull request is open."
	moveNote       = moveQueuedNote + " get_request_status reads what became of it."
	triageMoveNote = moveQueuedNote
)

var moveProjectProperty = map[string]any{"type": "string", "maxLength": event.MaxProjectNameLength,
	"description": "Gordon project name to move the task to."}

// moveTool is move_task for an agent with a task of its own.
var moveTool = writeTool(ToolMoveTask, "Move task", "Move your task, or a subtask you created, to another "+
	"configured project (a misfiled task). When your task was filed in the wrong project, move it yourself "+
	"instead of asking the owner to, say so on the task, and end your run: the move waits for the task's live "+
	"runs, yours included, to end. Refused while its pull request is open.", map[string]any{
	"project": moveProjectProperty,
	"task_id": map[string]any{"type": "integer", "minimum": 1,
		"description": "Gordon id of a subtask you created; omitted: your task."},
}, "project")

// triageMoveTool is move_task for the cluster triage identity.
var triageMoveTool = writeTool(ToolMoveTask, "Move triage task", "Move a task the cluster triage filed "+
	"(from find_triage_tasks) to another configured project.", map[string]any{
	"project": moveProjectProperty,
	"task_id": map[string]any{"type": "integer", "minimum": 1, "description": "Gordon task id."},
}, "project", "task_id")

type moveArgs struct {
	writeArgs
	Project string `json:"project"`
	TaskID  int64  `json:"task_id"`
}

// check refuses what the move command refuses by its shape.
func (a moveArgs) check() *toolError {
	if err := (event.Command{Key: "k", Task: 1, Name: event.CommandMove, Project: a.Project}).Validate(); err != nil {
		return invalid("project must be 1 to %d characters of A-Z a-z 0-9 . _ -", event.MaxProjectNameLength)
	}
	return a.writeArgs.check()
}

// configured refuses a project Gordon does not route, when the server
// knows the projects (without, the worker rejects it).
func (s *Server) configured(project string) *toolError {
	if s.reads.Projects != nil && !s.reads.Projects(project) {
		return fail(ResultNotFound, "project %q is not configured in Gordon", project)
	}
	return nil
}

// moveTask queues a move of the token's own task, or of a subtask its
// agent created (its proposal's task); any other task is refused the
// same whether or not it exists. A planning token's move carries its
// request (planOf), so Gordon plans the task again in its new project
// once the move is made.
func (s *Server) moveTask(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a moveArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	if err := s.configured(a.Project); err != nil {
		return nil, err
	}
	target := t
	if a.TaskID != 0 && a.TaskID != t.ID {
		if target, err = s.createdSubtask(ctx, t, a.TaskID); err != nil {
			return nil, err
		}
	}
	return s.sendWith(ctx, ToolMoveTask, target, a.writeArgs,
		event.Command{Name: event.CommandMove, Project: a.Project, PlanRequest: planOf(ctx)}, moveNote)
}

// createdSubtask is Gordon task id when it is the task of one of t's
// agent's proposals.
func (s *Server) createdSubtask(ctx context.Context, t scoped, id int64) (scoped, *toolError) {
	refused := fail(ResultRefused, "task %d is neither your task nor a subtask you created", id)
	if s.reads.Subtasks == nil {
		return scoped{}, refused
	}
	have, err := s.reads.Subtasks.AgentSubtasksOf(ctx, t.Row.ID)
	if err != nil {
		return scoped{}, s.unavailable("agent subtasks", err)
	}
	for _, p := range have.Items {
		if p.TaskID == id && p.Subtask != 0 {
			row, rerr := s.reads.Store.TaskByID(ctx, id)
			if rerr != nil {
				return scoped{}, s.unavailable("task row", rerr)
			}
			if row.ID != p.Subtask {
				return scoped{}, refused
			}
			return scoped{ID: id, Row: row}, nil
		}
	}
	return scoped{}, refused
}

// triageMoveTask queues a move of a cluster triage task.
func (s *Server) triageMoveTask(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
	var a moveArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := a.check(); err != nil {
		return nil, err
	}
	if a.TaskID <= 0 {
		return nil, invalid("task_id is required")
	}
	if err := s.configured(a.Project); err != nil {
		return nil, err
	}
	key, terr := s.triageTaskKey(ctx, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	t := scoped{ID: a.TaskID}
	t.Row.ID = key
	return s.sendWith(ctx, ToolMoveTask, t, a.writeArgs, event.Command{Name: event.CommandMove, Project: a.Project},
		triageMoveNote)
}
