package store

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

// TaskStatus is a task's one status field (the tasks.status column).
type TaskStatus string

// Task statuses.
const (
	StatusBacklog      TaskStatus = "backlog"
	StatusQueued       TaskStatus = "queued"
	StatusRunning      TaskStatus = "running"
	StatusWaitingOnYou TaskStatus = "waiting_on_you"
	StatusReview       TaskStatus = "review"
	StatusReadyToMerge TaskStatus = "ready_to_merge"
	StatusDone         TaskStatus = "done"
	StatusWontDo       TaskStatus = "wont_do"
)

// TaskMode is what a task's run may do (the tasks.mode column).
type TaskMode string

// Task modes.
const (
	ModeAsk TaskMode = "ask"
	ModeDo  TaskMode = "do"
	ModeOps TaskMode = "ops"
	// ModeAWSApply and ModeAnsibleApply are retired: an ops task names
	// its target (TaskRow.OpsTarget) instead. Only a row an older
	// release wrote holds them, until MoveLabelledOpsTasks moves it.
	ModeAWSApply     TaskMode = "aws-apply"
	ModeAnsibleApply TaskMode = "ansible-apply"
)

// RelationKind is how a relation's task relates to its other task.
type RelationKind string

// Relation kinds: Task's parent is Other, Task is blocked by Other, the
// two are related (symmetric).
const (
	RelationParent    RelationKind = "parent"
	RelationBlockedBy RelationKind = "blocked_by"
	RelationRelated   RelationKind = "related"
)

// TaskRow is a task's typed fields, read by its Gordon id or its task
// key (Key). An empty Agent or Effort is "none given": a new task
// inherits its project's default (NULL without project settings), an
// existing one keeps what it has.
type TaskRow struct {
	// Key is the task's task key: what every table and key naming a
	// task by key holds. It is the Gordon id of a task Gordon created,
	// and the former Vikunja id of an imported task (tasks.task_key).
	Key     int64
	Project string
	Title   string
	Status  TaskStatus
	Mode    TaskMode
	// OpsTarget is an ops task's target (profile.OpsTargets), "" for
	// any other mode.
	OpsTarget   string
	Agent       string
	Effort      string
	Local       bool
	ManualSteps bool
	// FixSuggestions is the fix-suggestions flag: review bots' suggestions
	// start follow-ups on the task's pull requests. Reads set it; the task
	// sync never writes it (a new row takes its project's setting, and
	// the owner's set-fix-suggestions command sets it: SetFixSuggestions).
	FixSuggestions bool
	// Origin is what filed the task (OriginClusterTriage), "" for the owner,
	// or an agent other than the cluster triage agent. The task sync sets it
	// and never clears it.
	Origin TaskOrigin
	// AutoMerge is the auto-merge flag: the task carries the auto-merge
	// label its trusted creator made, so its pull request is merged once
	// ready. The task sync writes it from the labels; routing reads the
	// label itself from the fresh task, never this copy. Only TaskView
	// reads it.
	AutoMerge bool
	// Cores and Memory are the task's choices of cores and memory limit:
	// each the name of a choice of the dispatch configuration
	// (core_choices, memory_choices), "" for none: its runs then take the
	// configured default. TaskView reads them.
	Cores  string
	Memory string
	// Account is the task's choice of subscription account: the name of
	// an account its agent's runner lists (profile.Runner.Accounts), ""
	// for none: its runs then take the runner's default. A create-task
	// sets it, the owner's set-account changes it; TaskView reads it.
	Account string
	// Description is what a write fills the row's description with
	// while it has none (a create-task's stamp); nil leaves it as it is. Reads leave it nil: TaskDescription
	// reads it.
	Description *string
}

// TaskOrigin is what filed a task, when an agent filed it on its own (not
// the owner, nor an agent run on another task).
type TaskOrigin string

// Task origins: OriginNone for the owner or another agent, OriginClusterTriage
// for a task the cluster triage agent filed, OriginGlobalChat for the one
// task holding the global chat (created by its migration, in the reserved
// profile.GlobalChatProject).
const (
	OriginNone          TaskOrigin = ""
	OriginClusterTriage TaskOrigin = "cluster-triage"
	OriginGlobalChat    TaskOrigin = "global-chat"
)

// closedStatuses are the statuses of a closed task.
var closedStatuses = []string{string(StatusDone), string(StatusWontDo)}

// Closed reports a task closed: done or won't do.
func (r TaskRow) Closed() bool { return slices.Contains(closedStatuses, string(r.Status)) }

// TaskRelation is a relation between two tasks, by task key.
type TaskRelation struct {
	Task  int64
	Kind  RelationKind
	Other int64
}

// TaskByKey reads the task row whose task key is key (TaskRow.Key), with
// its Gordon id; pgx.ErrNoRows when it has none.
func (s *Store) TaskByKey(ctx context.Context, key int64) (int64, TaskRow, error) {
	var id int64
	r := TaskRow{Key: key}
	var status, mode, origin string
	err := s.pool.QueryRow(ctx, `SELECT id, project, title, status, mode, coalesce(agent, ''),
			coalesce(effort, ''), flag_local, flag_manual_steps, flag_fix_suggestions, coalesce(origin, '')
		FROM tasks WHERE task_key = $1`, key).
		Scan(&id, &r.Project, &r.Title, &status, &mode, &r.Agent, &r.Effort, &r.Local, &r.ManualSteps,
			&r.FixSuggestions, &origin)
	r.Status, r.Mode, r.Origin = TaskStatus(status), TaskMode(mode), TaskOrigin(origin)
	return id, r, err
}

// TaskByID reads the task row of Gordon task id; ErrNoTask when there is
// none.
func (s *Store) TaskByID(ctx context.Context, id int64) (TaskRow, error) {
	var r TaskRow
	var status, mode, origin string
	err := s.pool.QueryRow(ctx, `SELECT task_key, project, title, status, mode,
			coalesce(agent, ''), coalesce(effort, ''), flag_local, flag_manual_steps, flag_fix_suggestions, coalesce(origin, '')
		FROM tasks WHERE id = $1`, id).
		Scan(&r.Key, &r.Project, &r.Title, &status, &mode, &r.Agent, &r.Effort, &r.Local, &r.ManualSteps,
			&r.FixSuggestions, &origin)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskRow{}, ErrNoTask
	}
	r.Status, r.Mode, r.Origin = TaskStatus(status), TaskMode(mode), TaskOrigin(origin)
	return r, err
}

// RelatedKind is how a related task stands to the task whose relations
// are read: its parent, its subtask, a task it is blocked by, a task it
// blocks, or a related one.
type RelatedKind string

// Related kinds, both directions of the stored relations.
const (
	RelatedParent    RelatedKind = "parent"
	RelatedSubtask   RelatedKind = "subtask"
	RelatedBlockedBy RelatedKind = "blocked_by"
	RelatedBlocking  RelatedKind = "blocking"
	RelatedRelated   RelatedKind = "related"
)

// RelatedTask is one task related to another, with its Gordon id.
type RelatedTask struct {
	Kind RelatedKind
	ID   int64
	Row  TaskRow
}

// TaskRelationsOf reads every task related to Gordon task id, from both
// sides of the stored relations, ordered by kind and then id: none when
// it has none or there is no such task.
func (s *Store) TaskRelationsOf(ctx context.Context, id int64) ([]RelatedTask, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.kind, t.id, t.task_key, t.project, t.title, t.status, t.mode,
			coalesce(t.agent, ''), coalesce(t.effort, ''), t.flag_local, t.flag_manual_steps, t.flag_fix_suggestions,
			coalesce(t.origin, '')
		FROM (
			SELECT CASE kind WHEN 'parent' THEN 'parent' WHEN 'blocked_by' THEN 'blocked_by' ELSE 'related' END AS kind,
				other_id AS id
			FROM task_relations WHERE task_id = $1
			UNION ALL
			SELECT CASE kind WHEN 'parent' THEN 'subtask' WHEN 'blocked_by' THEN 'blocking' ELSE 'related' END,
				task_id
			FROM task_relations WHERE other_id = $1
		) r JOIN tasks t ON t.id = r.id
		ORDER BY r.kind, t.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RelatedTask, error) {
		var t RelatedTask
		var kind, status, mode, origin string
		err := row.Scan(&kind, &t.ID, &t.Row.Key, &t.Row.Project, &t.Row.Title, &status, &mode,
			&t.Row.Agent, &t.Row.Effort, &t.Row.Local, &t.Row.ManualSteps, &t.Row.FixSuggestions, &origin)
		t.Kind, t.Row.Status, t.Row.Mode = RelatedKind(kind), TaskStatus(status), TaskMode(mode)
		t.Row.Origin = TaskOrigin(origin)
		return t, err
	})
}
