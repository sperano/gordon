package mcp

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/store"
)

// Store is what the tools read from Gordon's database.
type Store interface {
	// TaskByID is the row of a Gordon task id; store.ErrNoTask when
	// there is none.
	TaskByID(ctx context.Context, id int64) (store.TaskRow, error)
	TaskRelationsOf(ctx context.Context, id int64) ([]store.RelatedTask, error)
	// TaskCreateKey is the create key of a Gordon task id ("" for none;
	// store.ErrNoTask when there is no such task): a run's start_task
	// reads whether its task filed it.
	TaskCreateKey(ctx context.Context, id int64) (string, error)
	// TaskPriorities are the priorities of the Gordon task ids that
	// have one.
	TaskPriorities(ctx context.Context, ids []int64) (map[int64]store.TaskPriority, error)
	// RelationReaches reports whether the stored relations of kind lead
	// from Gordon task from to Gordon task to (set_relation refuses
	// a parent or a blocker closing a cycle).
	RelationReaches(ctx context.Context, kind store.RelationKind, from, to int64) (bool, error)
	// TaskArchivedByID reports whether Gordon task id is archived (the
	// ask's owner's commands refuse one at once).
	TaskArchivedByID(ctx context.Context, id int64) (bool, error)
	TaskTranscript(ctx context.Context, id, after int64, limit int) ([]store.TranscriptRecord, error)
	// TaskDescription is the description of a Gordon task id.
	TaskDescription(ctx context.Context, id int64) (store.TaskDescription, error)
	// TaskAttachments are the attachments Gordon holds of a Gordon task
	// id, oldest first; AttachmentContent streams one's stored content
	// (store.ErrNoAttachment for one without).
	TaskAttachments(ctx context.Context, id int64) ([]store.StoredAttachment, error)
	// AttachmentOwner reads an attachment and the Gordon task it is
	// attached to (store.ErrNoAttachment for none): create_task's
	// copy_attachments copies only those of tasks the token reads.
	AttachmentOwner(ctx context.Context, id int64) (int64, store.StoredAttachment, error)
	// SearchTasks finds tasks across every project for the global chat
	// identity.
	SearchTasks(ctx context.Context, q store.TaskSearch) ([]store.TaskView, error)
	AttachmentContent(ctx context.Context, id int64, start func(store.StoredAttachment) error,
		write func(chunk []byte) error) error
	// GordonTasksLabelled lists the newest tasks carrying a label whose
	// description holds a text and that keep accepts, and HasTaskLabel
	// reports one carrying a label: the cluster triage's tasks.
	GordonTasksLabelled(ctx context.Context, title, text string, keep func(string) bool, limit int) ([]store.LabelledTask, error)
	HasTaskLabel(ctx context.Context, id int64, title string) (bool, error)
}

// Reads are the server's sources.
type Reads struct {
	Store Store
	// Steps reads and declares post-merge steps (nil: the steps tools
	// answer unavailable), checked against StepRules.
	Steps     Steps
	StepRules StepRules
	// Commands stores the write tools' commands (nil: they answer
	// unavailable).
	Commands Commands
	// Descriptions writes an ask's description edit (nil:
	// edit_description answers unavailable).
	Descriptions DescriptionEditor
	// Plans records an ask's plan revisions (nil: propose_plan answers
	// unavailable).
	Plans PlanWriter
	// Projects reports whether a name is a configured project's: the
	// projects the cluster triage files in (nil: its tools answer
	// unavailable).
	Projects func(name string) bool
	// ProjectNames are the configured projects' names, where create_task
	// looks for the earlier create_task a blocked_by or blocking
	// request_id names (beside the new task's project).
	ProjectNames []string
	// Subtasks reads the agent's subtasks (nil: the subtask tools leave
	// the checks to the worker, and a call without request_id is always
	// new).
	Subtasks AgentSubtaskReader
	// RateLimits reads the GitHub rate limit readings (nil:
	// github_rate_limits answers unavailable).
	RateLimits RateLimitReader
	// Usage reads the usage report (nil: usage_report answers
	// unavailable).
	Usage UsageReader
	// Requests reads how far a queued write got (nil:
	// get_request_status answers unavailable).
	Requests RequestStatusReader
	// Roster is what list_agents reads (nil: it answers unavailable).
	Roster *Roster
	// ImageBuilds are an ask's image builds (nil: image builds are off,
	// and submit_image_build answers unavailable).
	ImageBuilds *ImageBuilds
	// Images stores attach_image's images (nil: it answers unavailable).
	Images ImageStore
	// Asks reads whether an ask token tied to its ask is accepted (nil:
	// every such token is refused).
	Asks AskStates
}

// scoped is a task a call may read: its Gordon id and row.
type scoped struct {
	ID  int64
	Row store.TaskRow
	// Scope is the Gordon ids the token reads (its task and the tasks
	// related to it) when the task is a related one; nil for the token's
	// own task, all of whose relations are in scope, and for any task an
	// ask names (it reads every task).
	Scope map[int64]bool
	// Kind is how a related task stands to the token's own task; "" for
	// the own task and for any task an ask names.
	Kind store.RelatedKind
}

// within reports whether the token reads Gordon task id, a task related
// to the scoped one.
func (t scoped) within(id int64) bool { return t.Scope == nil || t.Scope[id] }

// anyTaskKey is the context key marking an ask token's call, which reads
// any task (withAnyTask).
type anyTaskKey struct{}

// withAnyTask is ctx for a call of an ask token: target resolves any
// existing task, not only the asked task's direct relations, so an ask
// reads, relates and commands every task the owner can.
func withAnyTask(ctx context.Context) context.Context {
	return context.WithValue(ctx, anyTaskKey{}, true)
}

// readsAnyTask reports whether ctx's call reaches any task (withAnyTask).
func readsAnyTask(ctx context.Context) bool {
	all, _ := ctx.Value(anyTaskKey{}).(bool)
	return all
}

// errNoOwnRow answers a call of a task token whose task has no Gordon
// row yet.
const errNoOwnRow = "your task has no Gordon row yet: the task sync adds it within minutes"

// target resolves a call's task_id for the agent of Gordon task own:
// its own task when taskID is 0, else a task directly related to it (any
// existing task for an ask: anyTask). A task outside that scope is
// refused the same whether or not it exists, so the answer tells nothing
// about other tasks.
func (s *Server) target(ctx context.Context, own, taskID int64) (scoped, *toolError) {
	id := own
	row, err := s.reads.Store.TaskByID(ctx, own)
	if errors.Is(err, store.ErrNoTask) {
		return scoped{}, fail(ResultNotFound, errNoOwnRow)
	}
	if err != nil {
		return scoped{}, s.unavailable("task row", err)
	}
	if taskID == 0 || taskID == id {
		return scoped{ID: id, Row: row}, nil
	}
	if readsAnyTask(ctx) {
		return s.anyTask(ctx, taskID)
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
			return scoped{ID: r.ID, Row: r.Row, Scope: scope, Kind: r.Kind}, nil
		}
	}
	return scoped{}, fail(ResultRefused, "task %d is neither your task nor directly related to it", taskID)
}

// anyTask resolves Gordon task id for an ask, which reads every task: its
// whole neighbourhood is in scope (Scope nil).
func (s *Server) anyTask(ctx context.Context, id int64) (scoped, *toolError) {
	row, err := s.reads.Store.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return scoped{}, fail(ResultNotFound, errTaskNotFound, id)
	case err != nil:
		return scoped{}, s.unavailable("task row", err)
	}
	return scoped{ID: id, Row: row}, nil
}

// errTaskNotFound answers a call naming a Gordon task id that names no
// task.
const errTaskNotFound = "task %d not found"

// unavailable logs a failed read (never its arguments) and answers it.
func (s *Server) unavailable(what string, err error) *toolError {
	s.log.Warn("mcp read failed", "read", what, "err", err)
	return fail(ResultUnavailable, "%s unavailable, retry later", what)
}
