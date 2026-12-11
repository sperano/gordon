package mcp

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// Store is what the tools read from Gordon's database.
type Store interface {
	// TaskByVikunjaID is the row mirroring a Vikunja task with its Gordon
	// id; pgx.ErrNoRows when it has none.
	TaskByVikunjaID(ctx context.Context, vikunjaID int64) (int64, store.TaskRow, error)
	// TaskByID is the row of a Gordon task id; store.ErrNoTask when
	// there is none.
	TaskByID(ctx context.Context, id int64) (store.TaskRow, error)
	TaskRelationsOf(ctx context.Context, id int64) ([]store.RelatedTask, error)
	TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []store.TranscriptRecord, error)
	// TaskAttachments are the attachments Gordon holds of a Gordon task
	// id, oldest first; AttachmentContent streams one's stored content
	// (store.ErrNoAttachment for one without).
	TaskAttachments(ctx context.Context, id int64) ([]store.StoredAttachment, error)
	AttachmentContent(ctx context.Context, id int64, start func(store.StoredAttachment) error,
		write func(chunk []byte) error) error
}

// Vikunja is what the tools read from Vikunja: what Gordon's rows do not
// hold yet (descriptions).
type Vikunja interface {
	Task(ctx context.Context, id int64) (event.Task, error)
	// SearchTasks lists the tasks matching filter whose title or
	// description holds search: the cluster triage's fingerprint search.
	SearchTasks(ctx context.Context, search, filter string) ([]event.Task, error)
}

// Reads are the server's sources.
type Reads struct {
	Store   Store
	Vikunja Vikunja
	// Steps reads and declares post-merge steps (nil: the steps tools
	// answer unavailable), checked against StepRules.
	Steps     Steps
	StepRules StepRules
	// Commands stores the write tools' commands (nil: they answer
	// unavailable).
	Commands Commands
	// Projects reports whether a name is a configured project's: the
	// projects the cluster triage files in (nil: its tools answer
	// unavailable).
	Projects func(name string) bool
	// Subtasks reads the agent's subtasks (nil: the subtask tools leave
	// the checks to the worker, and a call without request_id is always
	// new).
	Subtasks AgentSubtaskReader
}

// scoped is a task a call may read: its Gordon id and row.
type scoped struct {
	ID  int64
	Row store.TaskRow
	// Scope is the Gordon ids the token reads (its task and the tasks
	// related to it) when the task is a related one; nil for the token's
	// own task, all of whose relations are in scope.
	Scope map[int64]bool
	// Project, for an ask token, is the project whose tasks it reads:
	// Scope is unused.
	Project string
}

// within reports whether the token reads r, a task related to the
// scoped one.
func (t scoped) within(r store.RelatedTask) bool {
	if t.Project != "" {
		return r.Row.Project == t.Project
	}
	return t.Scope == nil || t.Scope[r.ID]
}

// targetOf resolves a read call's task_id for principal who: an ask
// token's within its project, a task token's within its task's scope.
func (s *Server) targetOf(ctx context.Context, who Principal, taskID int64) (scoped, *toolError) {
	if who.Project != "" {
		return s.projectTarget(ctx, who.Project, taskID)
	}
	return s.target(ctx, who.Task, taskID)
}

// projectTarget resolves an ask token's task_id, which it must name: a
// task of project. A task of another project is refused the same
// whether or not it exists.
func (s *Server) projectTarget(ctx context.Context, project string, taskID int64) (scoped, *toolError) {
	if taskID == 0 {
		return scoped{}, &toolError{result: ResultInvalid, rpc: true,
			msg: "task_id is required: the Gordon task id the ask names"}
	}
	row, err := s.reads.Store.TaskByID(ctx, taskID)
	if err != nil && !errors.Is(err, store.ErrNoTask) {
		return scoped{}, s.unavailable("task row", err)
	}
	if err != nil || row.Project != project {
		return scoped{}, fail(ResultRefused, "task %d is not a task of project %s", taskID, project)
	}
	return scoped{ID: taskID, Row: row, Project: project}, nil
}

// target resolves a call's task_id for the agent of Vikunja task own:
// its own task when taskID is 0, else a task directly related to it. A
// task outside that scope is refused the same whether or not it exists,
// so the answer tells nothing about other tasks.
func (s *Server) target(ctx context.Context, own, taskID int64) (scoped, *toolError) {
	id, row, err := s.reads.Store.TaskByVikunjaID(ctx, own)
	if errors.Is(err, pgx.ErrNoRows) {
		return scoped{}, fail(ResultNotFound, "your task has no Gordon row yet: the task sync adds it within minutes")
	}
	if err != nil {
		return scoped{}, s.unavailable("task row", err)
	}
	if taskID == 0 || taskID == id {
		return scoped{ID: id, Row: row}, nil
	}
	related, err := s.reads.Store.TaskRelationsOf(ctx, id)
	if err != nil {
		return scoped{}, s.unavailable("task relations", err)
	}
	scope := map[int64]bool{id: true}
	for _, r := range related {
		scope[r.ID] = true
	}
	for _, r := range related {
		if r.ID == taskID {
			return scoped{ID: r.ID, Row: r.Row, Scope: scope}, nil
		}
	}
	return scoped{}, fail(ResultRefused, "task %d is neither your task nor directly related to it", taskID)
}

// unavailable logs a failed read (never its arguments) and answers it.
func (s *Server) unavailable(what string, err error) *toolError {
	s.log.Warn("mcp read failed", "read", what, "err", err)
	return fail(ResultUnavailable, "%s unavailable, retry later", what)
}

// vikunjaError answers a failed Vikunja read: not found, or unavailable.
func (s *Server) vikunjaError(what string, err error) *toolError {
	if upstream.ClassOf(err) == upstream.NotFound {
		return fail(ResultNotFound, "%s not found in Vikunja", what)
	}
	return s.unavailable(what, err)
}
