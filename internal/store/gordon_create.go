package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The creates of Gordon-only tasks, each once per create key, and the
// reads that find a task created for one purpose.

// NewGordonTask is a task Gordon creates for itself only: its create
// key (CreateKey), its row's fields, its labels and its relations to
// other tasks, by relation kind and Gordon id.
type NewGordonTask struct {
	CreateKey string
	Row       TaskRow
	Labels    []TaskLabel
	Relations []KeyedRelation
}

// KeyedRelation is a relation a new task has: Kind is the kind
// (a set-relation action's) from the new task's side, Other the other task's Gordon id.
type KeyedRelation struct {
	Kind  string
	Other int64
}

// The kinds of create keys: what created a Gordon-only task.
const (
	CreateTask      = "task"
	CreateSubtask   = "subtask"
	CreatePushTask  = "push-task"
	CreateMajorTask = "major-task"
)

// CreateKey is the create key of a Gordon-only task: the kind of the
// action that creates it and the action's command key, which names the
// task it creates.
func CreateKey(kind, key string) string { return kind + ":" + key }

// CreatedByGordon reports a task Gordon created on its own (a push
// rule's, a Renovate major's), not on someone's command: the tasks a
// tasks that Gordon's own user created stood for.
func (t GordonTask) CreatedByGordon() bool {
	kind, _, _ := strings.Cut(t.CreatedKey, ":")
	return kind == CreatePushTask || kind == CreateMajorTask
}

// CreateGordonTask inserts the Gordon-only task t unless a task with its
// create key exists, in one transaction with its labels and relations,
// and returns its Gordon id and whether this call created
// it. A retried create finds the task its first attempt inserted, with
// everything that attempt wrote: nothing is created twice. Its agent and
// effort default to its project's settings, its fix-suggestions flag to
// the project's (DefaultFixSuggestions without settings); no mode is do.
func (s *Store) CreateGordonTask(ctx context.Context, t NewGordonTask) (int64, bool, error) {
	if strings.TrimSpace(t.CreateKey) == "" {
		return 0, false, ErrNoCreateKey
	}
	if t.Row.Mode == "" {
		t.Row.Mode = ModeDo
	}
	var id int64
	var created bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO tasks
				(project, title, status, mode, agent, effort, flag_local, flag_manual_steps, flag_fix_suggestions,
					description, create_key, flag_auto_merge, cores, memory, ops_target, account, priority)
			SELECT $1, $2, 'backlog', $3, coalesce(nullif($4, ''), ps.default_agent),
				coalesce(nullif($5, ''), ps.default_effort), $6, $7, coalesce(ps.fix_suggestions, $8), $9, $10, $11,
				nullif($12, ''), nullif($13, ''), nullif($14, ''), nullif($15, ''), $16
			FROM (SELECT $1::text AS project) p LEFT JOIN project_settings ps ON ps.project = p.project
			ON CONFLICT (create_key) DO NOTHING RETURNING id`,
			t.Row.Project, t.Row.Title, string(t.Row.Mode), t.Row.Agent, t.Row.Effort, t.Row.Local,
			t.Row.ManualSteps, DefaultFixSuggestions, t.Row.Description, t.CreateKey, t.Row.AutoMerge,
			t.Row.Cores, t.Row.Memory, t.Row.OpsTarget, t.Row.Account, string(newTaskPriority(t.Row.Priority))).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			if err := tx.QueryRow(ctx, `SELECT id FROM tasks WHERE create_key = $1`, t.CreateKey).Scan(&id); err != nil {
				return err
			}
			return linkAlertTask(ctx, tx, id)
		}
		if err != nil {
			return fmt.Errorf("creating task %s: %w", t.CreateKey, err)
		}
		created = true
		if err := insertNewTaskLinks(ctx, tx, id, t); err != nil {
			return err
		}
		return linkAlertTask(ctx, tx, id)
	})
	if err != nil {
		return 0, false, err
	}
	return id, created, nil
}

// insertNewTaskLinks writes a new Gordon-only task's labels and
// relations.
func insertNewTaskLinks(ctx context.Context, tx pgx.Tx, id int64, t NewGordonTask) error {
	for _, l := range t.Labels {
		if _, err := tx.Exec(ctx, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, id, l.Title, l.CreatedBy); err != nil {
			return fmt.Errorf("label %q on new task %d: %w", l.Title, id, err)
		}
	}
	for _, r := range t.Relations {
		from, stored, to, ok := storedEdge(id, r.Kind, r.Other)
		if !ok {
			return fmt.Errorf("relation kind %q", r.Kind)
		}
		if _, err := writeEdge(ctx, tx, from, stored, to, false); err != nil {
			return err
		}
	}
	return nil
}

// GordonTaskByCreateKey reads the Gordon id of the Gordon-only task the
// create key made; ok is false while there is none.
func (s *Store) GordonTaskByCreateKey(ctx context.Context, createKey string) (int64, bool, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM tasks WHERE create_key = $1`, createKey).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// RuleTask is a task a push-trigger rule's mark search found: its task
// key, its description, and whether it was imported
// (Legacy: created before Gordon created its tasks itself, so only its
// recorded creator, tasks.created_by, says Gordon made it).
type RuleTask struct {
	Key         int64
	Description string
	Legacy      bool
}

// pushRuleTasksQuery is PushRuleTasks' read, project $1's tasks from
// tasks_project, the newest first.
const pushRuleTasksQuery = `SELECT id, description, created_by IS NOT NULL FROM tasks
	WHERE project = $1 AND description LIKE '%' || $2 || '%'
		AND (created_by IS NOT NULL OR create_key LIKE $3 || ':%')
		AND (status IN ('done', 'wont_do')) = $4
	ORDER BY id DESC LIMIT $5`

// PushRuleTasks reads the newest tasks of project carrying the push mark
// prefix markPrefix (pushtask.MarkText's up to its commit) that are
// closed or not as asked, newest first, at most limit: the Gordon-only
// ones a push-trigger rule created (their create key says so: a mark
// pasted into another Gordon-only task counts for nothing), and the ones
// imported with a recorded creator, which the caller checks.
func (s *Store) PushRuleTasks(ctx context.Context, project, markPrefix string, closed bool, limit int) ([]RuleTask, error) {
	rows, err := s.pool.Query(ctx, pushRuleTasksQuery, project, markPrefix, CreatePushTask, closed, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RuleTask, error) {
		var t RuleTask
		err := r.Scan(&t.Key, &t.Description, &t.Legacy)
		return t, err
	})
}

// MarkedTasks reports the tasks Gordon created for one purpose: own,
// the Gordon-only task of the create key, else legacy, the Gordon ids of
// the tasks of project imported with a recorded creator
// whose description holds mark and that match accepts (a mark's own
// syntax: one mark may be another's prefix), newest first; the caller
// checks their creator.
func (s *Store) MarkedTasks(ctx context.Context, createKey, project, mark string,
	match func(description string) bool) (own bool, legacy []int64, err error) {
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE create_key = $1)`, createKey).
		Scan(&own); err != nil || own {
		return own, nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, description FROM tasks WHERE project = $1
		AND created_by IS NOT NULL AND position($2 in description) > 0 ORDER BY id DESC`, project, mark)
	if err != nil {
		return false, nil, err
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RuleTask, error) {
		var t RuleTask
		err := r.Scan(&t.Key, &t.Description)
		return t, err
	})
	for _, t := range found {
		if match(t.Description) {
			legacy = append(legacy, t.Key)
		}
	}
	return false, legacy, err
}
