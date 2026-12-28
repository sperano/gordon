package mcp

import (
	"context"
	"encoding/json"

	"github.com/sperano/gordon/internal/event"
)

// askCreateTaskNote tells an ask what its create_task queued.
const askCreateTaskNote = "Queued: Gordon creates the task shortly in the project's backlog, related to the asked " +
	"task, as a proposal that waits for the owner's go on the asked task (with its agent's proposed subtasks; " +
	"they may reject it). Nothing starts it but the owner, after the go. It appears in list_subtasks' " +
	"proposals of the asked task once created; get_request_status (tool create_task) reads what became of it."

// askCreateTaskTool is create_task as an ask token lists it: it files a
// proposal of the asked task, not a backlog task.
var askCreateTaskTool = func() tool {
	t := createTaskTool
	t.Description = "File a standalone task (not a subtask) in a configured project, the asked task's when " +
		"project is omitted, as a proposal of the asked task: Gordon relates it to the asked task and holds it " +
		"for the owner's go, which the owner gives or refuses on the asked task's page with its proposed " +
		"subtasks (approve_subtasks, reject_subtasks); a rejected one is closed as won't do, an approved one " +
		"waits in its project's backlog until the owner starts it. Prefer create_subtasks for a split of the " +
		"asked task. " + randomRequestIDNote
	return t
}()

// askCreateTask is an ask's create_task: a standalone proposal of the
// asked task, in the project a names (the asked task's by default),
// decided by the owner as the asked task's subtasks are. It is a
// create-subtasks on the asked task, so the proposal is recorded and its
// task created as an agent's subtask's are, related to the asked task
// instead of its subtask; the asked task being itself a subtask does not
// refuse it.
func (s *Server) askCreateTask(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a createTaskArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	project := a.Project
	if project == "" {
		project = t.Row.Project
	}
	if err := s.configured(project); err != nil {
		return nil, err
	}
	if err := s.checkCopies(ctx, t.ID, a.CopyAttachments); err != nil {
		return nil, err
	}
	mode := a.Mode
	if mode == "" {
		mode = event.SubtaskDo
	}
	c := event.Command{Name: event.CommandCreateSubtasks, Subtasks: &event.CommandSubtasks{Standalone: true,
		Items: []event.CommandNewSubtask{{Title: a.Title, Description: a.Description, Mode: mode, Agent: a.Agent,
			Effort: a.Effort, Priority: a.Priority, Project: project, CopyAttachments: a.CopyAttachments}}}}
	if err := s.checkProposalRoom(ctx, t, 1); err != nil {
		return nil, err
	}
	return s.sendWith(ctx, ToolCreateTask, t, a.writeArgs, c, askCreateTaskNote)
}
