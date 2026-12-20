package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
)

// Every task is Gordon's alone (nextgen Gordon M5.2): its row is all
// there is, read and written by its task key (TaskRow.Key: the former Vikunja
// id of an imported task, the Gordon id of one Gordon created),
// with its labels in task_labels and its relations in task_relations. The
// names saying "Gordon-only" date from when another tracker still held some tasks.

// TaskLabel is a label of a task and whom it counts as created by.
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

// GordonTask is a task as the router reads it.
type GordonTask struct {
	// ID is its Gordon id; Row.Key its task key.
	ID          int64
	Row         TaskRow
	Description string
	CreatedKey  string
	// Creator is who created an imported task
	// (tasks.created_by); "" for a task Gordon created.
	Creator   string
	Labels    []TaskLabel
	Relations []KeyedRelated
}

// Done reports a closed task: done or won't do.
func (t GordonTask) Done() bool { return t.Row.Status == StatusDone || t.Row.Status == StatusWontDo }

// ErrNoCreateKey is a create without its command key.
var ErrNoCreateKey = errors.New("a task Gordon creates needs its create key")

// GordonTaskByKey reads the task whose task key is key; ok is false when
// key names none.
func (s *Store) GordonTaskByKey(ctx context.Context, key int64) (GordonTask, bool, error) {
	var t GordonTask
	var status, mode, createKey, origin string
	err := s.pool.QueryRow(ctx, `SELECT t.id, t.project, t.title, t.status, t.mode, coalesce(t.agent, ''),
			coalesce(t.effort, ''), t.flag_local, t.flag_manual_steps, t.flag_fix_suggestions, t.flag_auto_merge,
			coalesce(t.cores, ''), coalesce(t.memory, ''), coalesce(t.description, ''), coalesce(t.create_key, ''),
			coalesce(t.created_by, ''), coalesce(t.origin, ''), coalesce(t.ops_target, ''), coalesce(t.account, '')
		FROM tasks t WHERE t.task_key = $1`, key).
		Scan(&t.ID, &t.Row.Project, &t.Row.Title, &status, &mode, &t.Row.Agent, &t.Row.Effort, &t.Row.Local,
			&t.Row.ManualSteps, &t.Row.FixSuggestions, &t.Row.AutoMerge, &t.Row.Cores, &t.Row.Memory,
			&t.Description, &createKey, &t.Creator, &origin, &t.Row.OpsTarget, &t.Row.Account)
	if errors.Is(err, pgx.ErrNoRows) {
		return GordonTask{}, false, nil
	}
	if err != nil {
		return GordonTask{}, false, err
	}
	t.Row.Key, t.Row.Status, t.Row.Mode, t.CreatedKey = key, TaskStatus(status), TaskMode(mode), createKey
	t.Row.Origin = TaskOrigin(origin)
	if t.Labels, err = s.taskLabels(ctx, t.ID); err != nil {
		return GordonTask{}, false, err
	}
	t.Relations, err = s.keyedRelations(ctx, key)
	return t, err == nil, err
}

// keyedRelations reads every task related to the task keyed key, both
// sides of the stored relations, ordered by kind then Gordon id.
func (s *Store) keyedRelations(ctx context.Context, key int64) ([]KeyedRelated, error) {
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
		WHERE me.task_key = $1
		ORDER BY r.kind, o.id`, key)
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

// taskLabels reads the labels of the task of Gordon id id, by title.
func (s *Store) taskLabels(ctx context.Context, id int64) ([]TaskLabel, error) {
	rows, err := s.pool.Query(ctx, `SELECT title, created_by FROM task_labels WHERE task_id = $1 ORDER BY title`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TaskLabel])
}

// flagLabels are the labels a task's flags stand for, which a label
// write keeps its row's flag columns equal to.
var flagLabels = map[string]string{route.LocalLabel: "flag_local", route.ManualStepsLabel: "flag_manual_steps"}

// SetTaskLabel puts the label title on the task keyed key, as created
// by createdBy, or takes it off; a flag's label also sets its flag. A
// label it already carries keeps its creator, unless the add is trusted
// (createdBy is the trusted creator): then it becomes createdBy's, as
// the trusted label supersedes an untrusted one of the same title.
// ErrNoTask when key names no task.
func (s *Store) SetTaskLabel(ctx context.Context, key int64, title, createdBy string, on, trusted bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := lockTask(ctx, tx, key)
		if err != nil {
			return err
		}
		q := `DELETE FROM task_labels WHERE task_id = $1 AND title = $2`
		args := []any{id, title}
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
		_, err = tx.Exec(ctx, `UPDATE tasks SET `+col+` = $2, updated_at = now() WHERE id = $1 AND `+col+` <> $2`,
			id, on)
		return err
	})
}

// SyncGordonAutoMerge sets the task's auto-merge flag to whether it
// carries the label title as creator made it: the copy of the trusted
// auto-merge label the web app reads. ErrNoTask when key names no task.
func (s *Store) SyncGordonAutoMerge(ctx context.Context, key int64, title, creator string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := lockTask(ctx, tx, key)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE tasks t SET flag_auto_merge = l.has, updated_at = now()
			FROM (SELECT EXISTS (SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $2 AND created_by = $3)
				AS has) l
			WHERE t.id = $1 AND t.flag_auto_merge <> l.has`, id, title, creator)
		return err
	})
}

// lockTask locks the row of the task keyed key and returns its Gordon
// id, ErrNoTask when there is none.
func lockTask(ctx context.Context, tx pgx.Tx, key int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM tasks WHERE task_key = $1 FOR NO KEY UPDATE`, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("task key %d: %w", key, ErrNoTask)
	}
	return id, err
}

// The relation kinds, as a set-relation action names them.
const (
	RelationActionParentTask = "parenttask"
	RelationActionSubtask    = "subtask"
	RelationActionBlocked    = "blocked"
	RelationActionBlocking   = "blocking"
	RelationActionRelated    = "related"
)

// storedEdge is the relation (task key, kind, other key) folded
// into the one direction task_relations stores, by task key; ok is false
// for an unknown kind.
func storedEdge(key int64, kind string, other int64) (from int64, stored RelationKind, to int64, ok bool) {
	switch kind {
	case RelationActionParentTask:
		return key, RelationParent, other, true
	case RelationActionSubtask:
		return other, RelationParent, key, true
	case RelationActionBlocked:
		return key, RelationBlockedBy, other, true
	case RelationActionBlocking:
		return other, RelationBlockedBy, key, true
	case RelationActionRelated:
		return min(key, other), RelationRelated, max(key, other), true
	}
	return 0, "", 0, false
}

// SetKeyedRelation relates the task keyed key to the one keyed other as
// the relation kind says, or removes the relation, in Gordon's
// relations: what a set-relation does. A task key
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

// SetGordonAgent makes agent the task's agent (its one assignee),
// ErrNoTask when key names no task.
func (s *Store) SetGordonAgent(ctx context.Context, key int64, agent string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := lockTask(ctx, tx, key)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE tasks SET agent = nullif($2, ''), updated_at = now()
			WHERE id = $1 AND agent IS DISTINCT FROM nullif($2, '')`, id, agent)
		return err
	})
}

// CloseGordonTask closes the open task: won't do when it carries the
// won't-do label, else done. A closed one keeps its status, and so does
// the global chat task, whose status Gordon never writes; ErrNoTask when
// key names no task.
// The new status settles its parent's wake as any status change does.
func (s *Store) CloseGordonTask(ctx context.Context, key int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return closeTask(ctx, tx, key) })
}

// closeTask is CloseGordonTask in tx.
func closeTask(ctx context.Context, tx pgx.Tx, key int64) error {
	id, err := lockTask(ctx, tx, key)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE tasks SET updated_at = now(), status = CASE WHEN EXISTS
			(SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $4) THEN $3 ELSE $2 END
		WHERE id = $1 AND status <> ALL($5) AND origin IS DISTINCT FROM '`+string(OriginGlobalChat)+`'`,
		id, string(StatusDone), string(StatusWontDo), route.WontDoLabel, closedStatuses)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return fireWakesOf(ctx, tx, []int64{key})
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

// LabelledTask is a task a label search found.
type LabelledTask struct {
	ID          int64
	Project     string
	Title       string
	Status      TaskStatus
	Description string
}

// GordonTasksLabelled lists the tasks carrying the label
// title whose description holds text and that keep accepts (a text's
// own syntax: one may be another's prefix), by Gordon id, at most limit
// (the newest kept: a refused one never takes the place of an older one
// kept).
func (s *Store) GordonTasksLabelled(ctx context.Context, title, text string, keep func(description string) bool,
	limit int) ([]LabelledTask, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.id, t.project, t.title, t.status, coalesce(t.description, '')
		FROM tasks t
		WHERE position($2 in coalesce(t.description, '')) > 0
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

// HasTaskLabel reports the task of Gordon id id carrying the label title.
func (s *Store) HasTaskLabel(ctx context.Context, id int64, title string) (bool, error) {
	var yes bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_labels WHERE task_id = $1 AND title = $2)`,
		id, title).Scan(&yes)
	return yes, err
}
