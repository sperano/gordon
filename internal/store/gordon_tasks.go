package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
)

// A Gordon-only task is a task Gordon created without a Vikunja task
// (nextgen Gordon M5.2d): its row is all there is, keyed by its Gordon id
// (its task key, TaskRow.Key), with its labels in task_labels and its
// relations in task_relations alone.

// TaskLabel is a label of a Gordon-only task and whom it counts as
// created by.
type TaskLabel struct {
	Title     string
	CreatedBy string
}

// KeyedRelated is a task related to another, by task key, as a fresh
// read of the other task shows it: Kind is how it stands to that task.
type KeyedRelated struct {
	Kind     RelatedKind
	Key      int64
	GordonID int64
	Project  string
	Title    string
	Done     bool
}

// GordonTask is a Gordon-only task as the router reads it.
type GordonTask struct {
	// ID is its Gordon id, which is also its task key.
	ID          int64
	Row         TaskRow
	Description string
	CreatedKey  string
	Labels      []TaskLabel
	Relations   []KeyedRelated
}

// Done reports a closed task: done or won't do.
func (t GordonTask) Done() bool { return t.Row.Status == StatusDone || t.Row.Status == StatusWontDo }

// Gordon-only task errors.
var (
	// ErrNotGordonOnly is a Gordon-only write on a task Vikunja holds, or
	// on no task.
	ErrNotGordonOnly = errors.New("not a Gordon-only task")
	// ErrNoCreateKey is a Gordon-only create without its command key.
	ErrNoCreateKey = errors.New("a Gordon-only task needs its create key")
)

// GordonTaskByKey reads the Gordon-only task whose task key is key; ok is
// false when key names a task Vikunja holds or none.
func (s *Store) GordonTaskByKey(ctx context.Context, key int64) (GordonTask, bool, error) {
	t := GordonTask{ID: key}
	var status, mode, createKey string
	err := s.pool.QueryRow(ctx, `SELECT project, title, status, mode, coalesce(agent, ''), coalesce(effort, ''),
			flag_local, flag_manual_steps, flag_fix_suggestions, coalesce(cores, ''), coalesce(memory, ''),
			coalesce(description, ''), coalesce(create_key, '')
		FROM tasks WHERE id = $1 AND vikunja_id IS NULL`, key).
		Scan(&t.Row.Project, &t.Row.Title, &status, &mode, &t.Row.Agent, &t.Row.Effort, &t.Row.Local,
			&t.Row.ManualSteps, &t.Row.FixSuggestions, &t.Row.Cores, &t.Row.Memory, &t.Description, &createKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return GordonTask{}, false, nil
	}
	if err != nil {
		return GordonTask{}, false, err
	}
	t.Row.Key, t.Row.Status, t.Row.Mode, t.CreatedKey = key, TaskStatus(status), TaskMode(mode), createKey
	if t.Labels, err = s.taskLabels(ctx, key); err != nil {
		return GordonTask{}, false, err
	}
	t.Relations, err = s.keyedRelations(ctx, key, false)
	return t, err == nil, err
}

// IsGordonOnly reports a task key naming a Gordon-only task.
func (s *Store) IsGordonOnly(ctx context.Context, key int64) (bool, error) {
	var yes bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE id = $1 AND vikunja_id IS NULL)`, key).
		Scan(&yes)
	return yes, err
}

// GordonRelationsOf reads the relations of the task whose task key is
// key to the Gordon-only tasks: the ones Vikunja cannot list, since only
// Gordon holds them.
func (s *Store) GordonRelationsOf(ctx context.Context, key int64) ([]KeyedRelated, error) {
	return s.keyedRelations(ctx, key, true)
}

// keyedRelations reads every task related to the task keyed key, both
// sides of the stored relations, ordered by kind then Gordon id; with
// gordonOnly, only the Gordon-only ones.
func (s *Store) keyedRelations(ctx context.Context, key int64, gordonOnly bool) ([]KeyedRelated, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.kind, o.task_key, o.id, o.project, o.title,
			o.status IN ('done', 'wont_do')
		FROM tasks me CROSS JOIN LATERAL (
			SELECT CASE kind WHEN 'parent' THEN 'parent' WHEN 'blocked_by' THEN 'blocked_by' ELSE 'related' END AS kind,
				other_id AS id
			FROM task_relations WHERE task_id = me.id
			UNION ALL
			SELECT CASE kind WHEN 'parent' THEN 'subtask' WHEN 'blocked_by' THEN 'blocking' ELSE 'related' END,
				task_id
			FROM task_relations WHERE other_id = me.id
		) r JOIN tasks o ON o.id = r.id
		WHERE me.task_key = $1 AND (NOT $2 OR o.vikunja_id IS NULL)
		ORDER BY r.kind, o.id`, key, gordonOnly)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (KeyedRelated, error) {
		var r KeyedRelated
		var kind string
		err := row.Scan(&kind, &r.Key, &r.GordonID, &r.Project, &r.Title, &r.Done)
		r.Kind = RelatedKind(kind)
		return r, err
	})
}

// taskLabels reads a Gordon-only task's labels, by title.
func (s *Store) taskLabels(ctx context.Context, id int64) ([]TaskLabel, error) {
	rows, err := s.pool.Query(ctx, `SELECT title, created_by FROM task_labels WHERE task_id = $1 ORDER BY title`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TaskLabel])
}

// flagLabels are the labels a Gordon-only task's flags stand for, which
// a label write keeps its row's flag columns equal to (as the task sync
// does for a Vikunja task).
var flagLabels = map[string]string{route.LocalLabel: "flag_local", route.ManualStepsLabel: "flag_manual_steps"}

// SetTaskLabel puts the label title on the Gordon-only task keyed key,
// as created by createdBy, or takes it off; a flag's label also sets its
// flag. A label it already carries keeps its creator, unless the add is
// trusted (createdBy is the trusted creator): then it becomes
// createdBy's, as Vikunja would add the trusted label beside an
// untrusted one of the same title. ErrNotGordonOnly when key names no
// Gordon-only task.
func (s *Store) SetTaskLabel(ctx context.Context, key int64, title, createdBy string, on, trusted bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockGordonOnly(ctx, tx, key); err != nil {
			return err
		}
		q := `DELETE FROM task_labels WHERE task_id = $1 AND title = $2`
		args := []any{key, title}
		if on {
			q = `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, $2, $3)
				ON CONFLICT (task_id, title) DO UPDATE SET created_by = EXCLUDED.created_by
				WHERE $4 AND task_labels.created_by <> EXCLUDED.created_by`
			args = append(args, createdBy, trusted)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return fmt.Errorf("label %q on task %d: %w", title, key, err)
		}
		col, ok := flagLabels[title]
		if !ok {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE tasks SET `+col+` = $2, updated_at = now() WHERE id = $1 AND `+col+` <> $2`,
			key, on)
		return err
	})
}

// SyncGordonAutoMerge sets the Gordon-only task's auto-merge flag to
// whether it carries the label title as creator made it: the copy of the
// trusted auto-merge label the web app reads, which the task sync keeps
// for a Vikunja task. ErrNotGordonOnly when key names no Gordon-only
// task.
func (s *Store) SyncGordonAutoMerge(ctx context.Context, key int64, title, creator string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockGordonOnly(ctx, tx, key); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE tasks t SET flag_auto_merge = l.has, updated_at = now()
			FROM (SELECT EXISTS (SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $2 AND created_by = $3)
				AS has) l
			WHERE t.id = $1 AND t.flag_auto_merge <> l.has`, key, title, creator)
		return err
	})
}

// lockGordonOnly locks the Gordon-only task's row, ErrNotGordonOnly when
// there is none.
func lockGordonOnly(ctx context.Context, tx pgx.Tx, key int64) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE id = $1 AND vikunja_id IS NULL FOR NO KEY UPDATE`, key).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("task %d: %w", key, ErrNotGordonOnly)
	}
	return err
}

// Vikunja's relation kinds, as a set-relation action names them.
const (
	VikunjaParentTask = "parenttask"
	VikunjaSubtask    = "subtask"
	VikunjaBlocked    = "blocked"
	VikunjaBlocking   = "blocking"
	VikunjaRelated    = "related"
)

// storedEdge is the relation (task key, Vikunja kind, other key) folded
// into the one direction task_relations stores, by task key; ok is false
// for an unknown kind.
func storedEdge(key int64, kind string, other int64) (from int64, stored RelationKind, to int64, ok bool) {
	switch kind {
	case VikunjaParentTask:
		return key, RelationParent, other, true
	case VikunjaSubtask:
		return other, RelationParent, key, true
	case VikunjaBlocked:
		return key, RelationBlockedBy, other, true
	case VikunjaBlocking:
		return other, RelationBlockedBy, key, true
	case VikunjaRelated:
		return min(key, other), RelationRelated, max(key, other), true
	}
	return 0, "", 0, false
}

// SetKeyedRelation relates the task keyed key to the one keyed other as
// Vikunja's relation kind says, or removes the relation, in Gordon's
// relations alone: what a set-relation does when either task is
// Gordon-only, since Vikunja holds no relation to one. A task key
// naming no task is an error; the related pair is stored in Gordon id
// order. It reports whether a relation changed.
func (s *Store) SetKeyedRelation(ctx context.Context, key int64, kind string, other int64, remove bool) (bool, error) {
	from, stored, to, ok := storedEdge(key, kind, other)
	if !ok {
		return false, fmt.Errorf("relation kind %q", kind)
	}
	var changed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		changed, err = writeEdge(ctx, tx, from, stored, to, remove)
		return err
	})
	return changed, err
}

// writeEdge inserts (or with remove deletes) the stored relation between
// the tasks keyed from and to, a related pair in Gordon id order; it
// reports whether a row changed.
func writeEdge(ctx context.Context, tx pgx.Tx, from int64, stored RelationKind, to int64, remove bool) (bool, error) {
	ids, err := gordonIDsOfKeys(ctx, tx, from, to)
	if err != nil {
		return false, err
	}
	a, b := ids[0], ids[1]
	if stored == RelationRelated && a > b {
		a, b = b, a
	}
	q := `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	if remove {
		q = `DELETE FROM task_relations WHERE task_id = $1 AND kind = $2 AND other_id = $3`
	}
	tag, err := tx.Exec(ctx, q, a, string(stored), b)
	if err != nil {
		return false, fmt.Errorf("relation %d %s %d: %w", from, stored, to, err)
	}
	return tag.RowsAffected() > 0, nil
}

// HasKeyedRelation reports the relation SetKeyedRelation would write
// stored already.
func (s *Store) HasKeyedRelation(ctx context.Context, key int64, kind string, other int64) (bool, error) {
	from, stored, to, ok := storedEdge(key, kind, other)
	if !ok {
		return false, fmt.Errorf("relation kind %q", kind)
	}
	var yes bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_relations r
			JOIN tasks a ON a.id = r.task_id JOIN tasks b ON b.id = r.other_id
		WHERE r.kind = $2 AND ((a.task_key, b.task_key) = ($1, $3)
			OR ($2 = 'related' AND (a.task_key, b.task_key) = ($3, $1))))`, from, string(stored), to).Scan(&yes)
	return yes, err
}

// gordonIDsOfKeys maps two task keys to their Gordon ids, in order;
// ErrNoTask when either names no task.
func gordonIDsOfKeys(ctx context.Context, tx pgx.Tx, a, b int64) ([2]int64, error) {
	var out [2]int64
	for i, key := range []int64{a, b} {
		err := tx.QueryRow(ctx, `SELECT id FROM tasks WHERE task_key = $1`, key).Scan(&out[i])
		if errors.Is(err, pgx.ErrNoRows) {
			return out, fmt.Errorf("task key %d: %w", key, ErrNoTask)
		}
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// SetGordonAgent makes agent the Gordon-only task's agent (its one
// assignee), ErrNotGordonOnly when key names no Gordon-only task.
func (s *Store) SetGordonAgent(ctx context.Context, key int64, agent string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockGordonOnly(ctx, tx, key); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE tasks SET agent = nullif($2, ''), updated_at = now()
			WHERE id = $1 AND agent IS DISTINCT FROM nullif($2, '')`, key, agent)
		return err
	})
}

// CloseGordonTask closes the open Gordon-only task: what marking a
// Vikunja task done is for one, read as the task sync reads a done
// Vikunja task: won't do when it carries the won't-do label, else done.
// A closed one keeps its status; ErrNotGordonOnly when key names no
// Gordon-only task.
// The new status settles its parent's wake as any status change does.
func (s *Store) CloseGordonTask(ctx context.Context, key int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockGordonOnly(ctx, tx, key); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE tasks SET updated_at = now(), status = CASE WHEN EXISTS
				(SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $4) THEN $3 ELSE $2 END
			WHERE id = $1 AND status <> ALL($5)`,
			key, string(StatusDone), string(StatusWontDo), route.WontDoLabel, closedStatuses)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return fireWakesOf(ctx, tx, []int64{key})
	})
}

// TaskIDByKey is the Gordon id of the task keyed key; ErrNoTask when
// there is none.
func (s *Store) TaskIDByKey(ctx context.Context, key int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM tasks WHERE task_key = $1`, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoTask
	}
	return id, err
}

// LabelledTask is a Gordon-only task a label search found.
type LabelledTask struct {
	ID          int64
	Project     string
	Title       string
	Status      TaskStatus
	Description string
}

// GordonTasksLabelled lists the Gordon-only tasks carrying the label
// title whose description holds text and that keep accepts (a text's
// own syntax: one may be another's prefix), by Gordon id, at most limit
// (the newest kept: a refused one never takes the place of an older one
// kept).
func (s *Store) GordonTasksLabelled(ctx context.Context, title, text string, keep func(description string) bool,
	limit int) ([]LabelledTask, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.id, t.project, t.title, t.status, coalesce(t.description, '')
		FROM tasks t
		WHERE t.vikunja_id IS NULL AND position($2 in coalesce(t.description, '')) > 0
			AND EXISTS (SELECT 1 FROM task_labels l WHERE l.task_id = t.id AND l.title = $1)
		ORDER BY t.id DESC`, title, text)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LabelledTask
	for len(out) < limit && rows.Next() {
		var t LabelledTask
		var status string
		if err := rows.Scan(&t.ID, &t.Project, &t.Title, &status, &t.Description); err != nil {
			return nil, err
		}
		if t.Status = TaskStatus(status); keep(t.Description) {
			out = append(out, t)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(out)
	return out, nil
}

// HasTaskLabel reports the Gordon-only task id carrying the label title.
func (s *Store) HasTaskLabel(ctx context.Context, id int64, title string) (bool, error) {
	var yes bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $2)`,
		id, title).Scan(&yes)
	return yes, err
}
