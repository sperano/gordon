package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// ToolCreateTask files a standalone task, related to the agent's own.
const ToolCreateTask = "create_task"

// createTaskNote tells the agent what create_task queued (its relation
// to the agent's task in place of the %s); unrelatedTaskNote, what a
// workstation agent's create_task without task_id queued.
const (
	createTaskNote = "Queued: Gordon creates the task in the project's backlog shortly, %s; " +
		"it starts only when the owner starts it or asks for its start (start_task). It appears in " +
		"list_relations once created."
	unrelatedTaskNote = "Queued: Gordon creates the task in the project's backlog shortly, related to no task " +
		"but those blocked_by and blocking list; " +
		"nothing starts it but the owner."
)

// tasklessFiler is the filer of the tasks a workstation agent files
// without task_id: no Gordon id is 0, so their keys are apart from every
// task's.
const tasklessFiler int64 = 0

// createTaskTool is create_task for an agent with a task of its own.
var createTaskTool = writeTool(ToolCreateTask, "Create task", "File a standalone task (not a subtask) in a "+
	"configured project, your task's when project is omitted: work outside your task's scope, a follow-up or a "+
	"bug you found. Gordon relates it to your task and leaves it in the backlog: it starts only when the owner "+
	"starts it, or you do with start_task because the owner's message asks for that start. "+
	"Prefer create_subtasks for a split of your own task. When the new task cannot start before your task is "+
	"done (it needs your pull request merged), pass relation blocked_by: Gordon then never starts it while your "+
	"task is open. When it waits for other tasks, or they wait for it, list them in blocked_by or blocking: "+
	"Gordon task ids, or the request_id of an earlier create_task (a chain filed in one turn: pass request_id "+
	"on each call and list the previous one's). Never leave an order in the description alone: the answer "+
	"warns when the description reads like a dependency and no relation is set. "+derivedRequestIDNote, map[string]any{
	"project": map[string]any{"type": "string", "maxLength": event.MaxProjectNameLength,
		"description": "Gordon project name; omitted: your task's."},
	"title": map[string]any{"type": "string", "maxLength": event.MaxSubtaskTitle},
	"description": map[string]any{"type": "string", "maxLength": event.MaxSubtaskDescText,
		"description": "Markdown (GitHub flavour); raw HTML is dropped."},
	"agent":            map[string]any{"type": "string", "description": "Agent variant; omitted: the project's default."},
	"effort":           map[string]any{"type": "string", "description": "Effort; omitted: the project's and agent's."},
	"priority":         priorityProperty,
	"copy_attachments": copyAttachmentsProperty,
	"relation":         createTaskRelationProperty,
	"blocked_by":       taskRefsProperty("waits for (blocked by them)"),
	"blocking":         taskRefsProperty("blocks (they wait for it)"),
}, "title")

// CreatedTask is create_task's answer: Gordon queued the task, or a
// request_id queued before (Duplicate), whose first request is the one
// created. It carries no task id: the call answers once the command is
// stored, and the task is made after it, when the inbox's decision
// accepts the command (it may refuse it), by the outbox's create-task
// action; list_relations shows it then when it is related to the
// caller's task.
type CreatedTask struct {
	Project   string `json:"project"`
	RequestID string `json:"request_id"`
	Duplicate bool   `json:"duplicate"`
	Note      string `json:"note"`
	// Warning says the description reads like a dependency that no
	// relation records (dependencyWarning); "" when none.
	Warning string `json:"warning,omitempty"`
}

type createTaskArgs struct {
	writeArgs
	Project     string `json:"project"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Mode is tolerated, no longer offered: a call written when the tool
	// listed it may still send "do", the one mode an agent's task takes.
	Mode     string `json:"mode"`
	Agent    string `json:"agent"`
	Effort   string `json:"effort"`
	Priority string `json:"priority"`
	// CopyAttachments are the attachments (Gordon ids) the new task
	// takes copies of.
	CopyAttachments []int64 `json:"copy_attachments"`
	// Relation is how the new task stands to the caller's task
	// (createTaskRelations), "" for related.
	Relation event.RelationKind `json:"relation"`
	// BlockedBy and Blocking are the other tasks the new task waits for
	// and blocks: Gordon ids, or earlier create_task request ids.
	BlockedBy []taskRef `json:"blocked_by"`
	Blocking  []taskRef `json:"blocking"`
}

func (a createTaskArgs) check() *toolError {
	if a.Mode != "" && !slices.Contains(subtaskModes, a.Mode) {
		return invalid("mode must be one of %v", subtaskModes)
	}
	if err := checkPriority(a.Priority); err != nil {
		return err
	}
	if a.Relation != "" && !slices.Contains(createTaskRelations, a.Relation) {
		return invalid(errCreateTaskRelation, a.Relation, createTaskRelations)
	}
	if err := a.checkRefs(); err != nil {
		return err
	}
	return a.writeArgs.check()
}

// createTask queues a create-task in a configured project (the token's
// task's by default), related to the token's task as its relation says
// (related by default): the owner sees which task filed it, and the agent
// reads it among its related tasks. The relation rides in the create-task
// itself, so the task exists blocked (blocked_by) before anything can
// start it. It carries no
// origin: a task an agent working on another task files is the owner's
// kind of task (migration 0047_task_origin.sql).
func (s *Server) createTask(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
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
	d, terr := s.dependencies(ctx, &t, t.Row.ID, project, a)
	if terr != nil {
		return nil, terr
	}
	c := a.command(project, d.reqs, append([]event.CommandRelation{{Kind: a.relation(), Other: t.Row.ID}}, d.rels...)...)
	if err := s.deriveRequestID(ctx, t, &a.writeArgs, c); err != nil {
		return nil, err
	}
	if terr := s.refuseUnlessStored(ctx, d, t.Row.ID, project, a.RequestID); terr != nil {
		return nil, terr
	}
	warning := s.dependencyWarning(ctx, t.ID, a.Description, a.hasDependency())
	return s.sendCreateTask(ctx, a.writeArgs, c, t.Row.ID, warning)
}

// createUnrelatedTask queues a create-task a workstation agent files
// without task_id: in the project it names (required: no task supplies
// one), related to no task but those its blocked_by and blocking list,
// under tasklessFiler.
func (s *Server) createUnrelatedTask(ctx context.Context, raw json.RawMessage) (any, *toolError) {
	var a createTaskArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := a.check(); err != nil {
		return nil, err
	}
	if a.Project == "" {
		return nil, invalid("project is required without task_id")
	}
	if len(a.CopyAttachments) > 0 {
		return nil, invalid(errCopyTaskless)
	}
	if a.Relation != "" {
		return nil, invalid(errRelationTaskless)
	}
	if err := s.configured(a.Project); err != nil {
		return nil, err
	}
	d, terr := s.dependencies(ctx, nil, tasklessFiler, a.Project, a)
	if terr != nil {
		return nil, terr
	}
	if terr := s.refuseUnlessStored(ctx, d, tasklessFiler, a.Project, a.RequestID); terr != nil {
		return nil, terr
	}
	warning := s.dependencyWarning(ctx, 0, a.Description, a.hasDependency())
	return s.sendCreateTask(ctx, a.writeArgs, a.command(a.Project, d.reqs, d.rels...), tasklessFiler, warning)
}

// command is the create-task of a in project, related to relations and
// to the tasks of the earlier create-tasks reqs names: a do task, the
// one mode an agent's task takes.
func (a createTaskArgs) command(project string, reqs []event.CommandRequestRelation,
	relations ...event.CommandRelation) event.Command {
	return event.Command{Name: event.CommandCreateTask, Project: project, NewTask: &event.CommandNewTask{
		Title: a.Title, Description: a.Description, Mode: event.NewTaskDo, Agent: a.Agent, Effort: a.Effort,
		Priority: a.Priority, CopyAttachments: a.CopyAttachments, Relations: relations, RequestRelations: reqs}}
}

// sendCreateTask stores the create-task c the agents of task filer file
// (tasklessFiler: a workstation agent without task_id) under the call's
// request id (a fresh one when it has none), its answer carrying
// warning.
func (s *Server) sendCreateTask(ctx context.Context, w writeArgs, c event.Command, filer int64,
	warning string) (any, *toolError) {
	id := w.RequestID
	if id == "" {
		id = s.newRequestID()
	}
	c.Key = store.AgentFiledTaskKey(ToolCreateTask, filer, id)
	if err := c.Validate(); err != nil {
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	}
	_, dup, err := s.reads.Commands.AcceptAgentFiledTask(ctx, c, filer)
	note := unrelatedTaskNote
	if filer != tasklessFiler {
		note = fmt.Sprintf(createTaskNote, createTaskRelationNotes[c.NewTask.Relations[0].Kind])
	}
	if err != nil {
		return nil, s.unavailable("inbox", err)
	}
	return structured(CreatedTask{Project: c.Project, RequestID: id, Duplicate: dup, Note: note,
		Warning: warning}), nil
}
