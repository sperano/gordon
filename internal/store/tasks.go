package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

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
	ModeAsk          TaskMode = "ask"
	ModeDo           TaskMode = "do"
	ModeDiscuss      TaskMode = "discuss"
	ModeOps          TaskMode = "ops"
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

// TaskRow is a task's typed fields. The task sync keys it by its Vikunja
// task id; a read by Gordon id gives 0 for a task without a Vikunja task
// (NoVikunjaID), and every read gives its task key (Key). An
// empty Agent or Effort is "none given": a new task inherits its
// project's default (NULL without project settings), an existing one
// keeps what it has.
type TaskRow struct {
	VikunjaID int64
	// Key is the task's task key, set by reads (writes ignore it): what
	// every table and key naming a task by its Vikunja id holds. It is
	// the Vikunja id of a task Vikunja holds and the Gordon id of a task
	// only Gordon holds (tasks.task_key, migration v2 0043).
	Key         int64
	Project     string
	Title       string
	Status      TaskStatus
	Mode        TaskMode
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
	// (core_labels, memory_labels), "" for none. The task sync fills one
	// from the task's labels only while the row has none, so a choice
	// made in Gordon is never overwritten; TaskView reads them.
	Cores  string
	Memory string
	// Description is what a write fills the row's description with
	// while it has none (Vikunja's HTML: the task sync's, a create-task's
	// stamp); nil leaves it as it is. Reads leave it nil: TaskDescription
	// reads it.
	Description *string
}

// TaskOrigin is what filed a task, when an agent filed it on its own (not
// the owner, nor an agent run on another task).
type TaskOrigin string

// Task origins: OriginNone for the owner or another agent, OriginClusterTriage
// for a task the cluster triage agent filed.
const (
	OriginNone          TaskOrigin = ""
	OriginClusterTriage TaskOrigin = "cluster-triage"
)

// TaskRelation is a relation between two tasks, by Vikunja task id.
type TaskRelation struct {
	Task  int64
	Kind  RelationKind
	Other int64
}

// taskSyncLock serializes SyncTasks: two passes replacing the same
// tasks' relations at once could each delete what the other inserts.
const taskSyncLock = "gordon-task-sync"

// taskPassLockKey is the advisory lock a whole task sync pass holds
// ("gordon-p"), from its Vikunja reads to its writes: distinct from
// taskSyncLock, which SyncTasks takes on a pool connection inside it.
const taskPassLockKey int64 = 0x676f72646f6e2d70

// taskPassReleaseTimeout bounds the unlock and the close of the pass's
// lock session, so a database that stopped answering cannot hold the
// caller.
const taskPassReleaseTimeout = 5 * time.Second

// NoVikunjaID is TaskRow.VikunjaID of a task without a Vikunja task:
// Vikunja ids are positive.
const NoVikunjaID int64 = 0

// closedStatuses are the statuses OpenTasks leaves out.
var closedStatuses = []string{string(StatusDone), string(StatusWontDo)}

// SyncTasks upserts rows (the last row of a Vikunja id wins; an existing
// row keeps its status, a new one takes the row's or the backlog) and makes
// rels the whole set of relations touching those tasks: every other one
// touching them is deleted. A relation naming a task without a row is
// skipped. It returns how many task rows it inserted or changed.
func (s *Store) SyncTasks(ctx context.Context, rows []TaskRow, rels []TaskRelation) (int, error) {
	rows = lastPerTask(rows)
	if len(rows) == 0 {
		return 0, nil
	}
	var changed int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", taskSyncLock); err != nil {
			return fmt.Errorf("task sync lock: %w", err)
		}
		n, err := upsertTasks(ctx, tx, rows)
		if err != nil {
			return fmt.Errorf("upserting tasks: %w", err)
		}
		changed = n
		if err := replaceRelations(ctx, tx, rows, rels); err != nil {
			return fmt.Errorf("replacing task relations: %w", err)
		}
		// A row inserted closed settles an agent's subtask.
		if err := fireWakesOf(ctx, tx, syncedIDs(rows)); err != nil {
			return fmt.Errorf("firing wakes: %w", err)
		}
		return nil
	})
	return changed, err
}

// WithTaskSyncPass runs fn holding the database-wide task sync pass lock
// and reports true, or reports false without running fn when another
// session holds it: a replica's pass then skips instead of writing a
// Vikunja snapshot older than the one the running pass reads. The lock
// is taken on a session of its own, outside the pool, so fn keeps the
// pool; closing the session releases it in any case.
func (s *Store) WithTaskSyncPass(ctx context.Context, fn func(context.Context) error) (bool, error) {
	conn, err := pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig.Copy())
	if err != nil {
		return false, fmt.Errorf("task sync pass session: %w", err)
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), taskPassReleaseTimeout)
		defer cancel()
		_, _ = conn.Exec(release, "SELECT pg_advisory_unlock($1)", taskPassLockKey) //nolint:errcheck // the close below releases it too
		_ = conn.Close(release)                                                     //nolint:errcheck // a failed close still ends the session
	}()
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", taskPassLockKey).Scan(&locked); err != nil {
		return false, fmt.Errorf("task sync pass lock: %w", err)
	}
	if !locked {
		return false, nil
	}
	return true, fn(ctx)
}

// lastPerTask keeps each Vikunja id's last row, in first-seen order.
func lastPerTask(rows []TaskRow) []TaskRow {
	at := map[int64]int{}
	var out []TaskRow
	for _, r := range rows {
		if i, ok := at[r.VikunjaID]; ok {
			out[i] = r
			continue
		}
		at[r.VikunjaID] = len(out)
		out = append(out, r)
	}
	return out
}

// taskColumns are the unnest arguments upsertTasks binds, as u(...): an
// empty status is the backlog, an empty cores or memory choice or an
// empty origin none (NULL). label_ms is the manual-steps label; the flag is also set by
// post-merge steps left to run on an open task (post_merge_steps_pending).
const taskColumns = `(SELECT v, p, ti, coalesce(nullif(s, ''), 'backlog') AS s, m, a, e, l, label_ms,
		nullif(c, '') AS c, nullif(mem, '') AS mem, d, am, nullif(o, '') AS o, ord
	FROM unnest($1::bigint[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[],
		$8::boolean[], $9::boolean[], $10::text[], $11::text[], $12::text[], $13::boolean[], $14::text[])
		WITH ORDINALITY AS x(v, p, ti, s, m, a, e, l, label_ms, c, mem, d, am, o, ord)) AS u`

// manualSteps is the manual-steps flag of a row in status (an SQL
// expression) of the unnested u.
func manualSteps(status string) string {
	return `(u.label_ms OR (` + status + ` NOT IN ('done', 'wont_do') AND post_merge_steps_pending(u.v)))`
}

// KeptMode is the mode a row in mode row takes when Vikunja reads the
// task as vikunja: Vikunja's, but for an ask row Vikunja reads as do.
// Vikunja has no label for ask (the create-task that made the task wrote
// it), so a plain task there keeps its row's ask, as it keeps its effort.
// The write applies it in SQL (keptMode); the import's verify, here.
func KeptMode(row, vikunja TaskMode) TaskMode {
	if row == ModeAsk && vikunja == ModeDo {
		return row
	}
	return vikunja
}

// keptMode is KeptMode in SQL, for an existing row t and the unnested u;
// the two must stay equal (TestKeptModeSQLMirrorsKeptMode).
const keptMode = `(CASE WHEN t.mode = 'ask' AND u.m = 'do' THEN t.mode ELSE u.m END)`

// upsertTasks inserts the rows of new tasks, an empty status the backlog
// and an empty agent or effort inheriting their project's settings (NULL
// when it has none), the manual-steps flag also set by pending post-merge
// steps, then updates the existing ones but for their status, which
// Gordon's decisions own (route.StatusChange): there an empty agent,
// effort or origin keeps the row's, since Vikunja cannot say "the
// default" and an origin is not undone, and an ask row stays one while Vikunja says do (keptMode), and a cores or
// memory choice is filled only while the row has none. A row's
// description is filled only while it has none: an edit in Gordon, or
// the import's, is never overwritten. It returns how many rows it
// inserted or changed.
// Only the tasks without a row reach the insert: an identity value is
// drawn for every row offered to it, before ON CONFLICT drops it, so
// offering every task on each pass would spend Gordon ids on the rows that
// already have one (ON CONFLICT stays for a row a concurrent insert adds).
func upsertTasks(ctx context.Context, tx pgx.Tx, rows []TaskRow) (int, error) {
	args := taskArgs(rows)
	inserted, err := tx.Exec(ctx, `INSERT INTO tasks
			(vikunja_id, project, title, status, mode, agent, effort, flag_local, flag_manual_steps,
				flag_fix_suggestions, cores, memory, description, flag_auto_merge, origin)
		SELECT v, p, ti, s, m, coalesce(nullif(a, ''), ps.default_agent), coalesce(nullif(e, ''), ps.default_effort),
			l, `+manualSteps("u.s")+`, coalesce(ps.fix_suggestions, $15), c, mem, d, am, o
		FROM `+taskColumns+` LEFT JOIN project_settings ps ON ps.project = u.p
		WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.vikunja_id = u.v)
		ORDER BY ord
		ON CONFLICT (vikunja_id) DO NOTHING`, append(args, DefaultFixSuggestions)...)
	if err != nil {
		return 0, err
	}
	updated, err := tx.Exec(ctx, `UPDATE tasks t SET project = u.p, title = u.ti, mode = `+keptMode+`,
			agent = coalesce(nullif(u.a, ''), t.agent), effort = coalesce(nullif(u.e, ''), t.effort),
			flag_local = u.l, flag_manual_steps = `+manualSteps("t.status")+`,
			cores = coalesce(t.cores, u.c), memory = coalesce(t.memory, u.mem), archived_at = NULL,
			description = coalesce(t.description, u.d), flag_auto_merge = u.am,
			origin = coalesce(u.o, t.origin), updated_at = now()
		FROM `+taskColumns+`
		WHERE t.vikunja_id = u.v
			AND (t.project, t.title, t.mode, t.agent, t.effort, t.flag_local, t.flag_manual_steps, t.cores, t.memory,
				t.archived_at, t.description, t.flag_auto_merge, t.origin)
			IS DISTINCT FROM (u.p, u.ti, `+keptMode+`, coalesce(nullif(u.a, ''), t.agent),
				coalesce(nullif(u.e, ''), t.effort), u.l, `+manualSteps("t.status")+`, coalesce(t.cores, u.c),
				coalesce(t.memory, u.mem), NULL::timestamptz, coalesce(t.description, u.d), u.am,
				coalesce(u.o, t.origin))`, args...)
	if err != nil {
		return 0, err
	}
	return int(inserted.RowsAffected() + updated.RowsAffected()), nil
}

// taskArgs are rows as taskColumns' arrays, $1 to $13.
func taskArgs(rows []TaskRow) []any {
	var (
		ids                                    []int64
		projects, titles, statuses, modes, ags []string
		efforts, cores, memories, origins      []string
		locals, manuals, autoMerges            []bool
		descriptions                           []*string
	)
	for _, r := range rows {
		ids, projects, titles = append(ids, r.VikunjaID), append(projects, r.Project), append(titles, r.Title)
		statuses, modes = append(statuses, string(r.Status)), append(modes, string(r.Mode))
		ags, efforts = append(ags, r.Agent), append(efforts, r.Effort)
		locals, manuals = append(locals, r.Local), append(manuals, r.ManualSteps)
		cores, memories = append(cores, r.Cores), append(memories, r.Memory)
		descriptions, autoMerges = append(descriptions, r.Description), append(autoMerges, r.AutoMerge)
		origins = append(origins, string(r.Origin))
	}
	return []any{ids, projects, titles, statuses, modes, ags, efforts, locals, manuals, cores, memories, descriptions,
		autoMerges, origins}
}

// edge is a relation by Gordon task id.
type edge struct {
	task  int64
	kind  RelationKind
	other int64
}

// replaceRelations deletes the relations touching rows' tasks that rels
// lacks and inserts the ones they lack. A relation to a Gordon-only task
// is never deleted: Vikunja cannot list it, so rels never has it.
func replaceRelations(ctx context.Context, tx pgx.Tx, rows []TaskRow, rels []TaskRelation) error {
	scope := make([]int64, len(rows))
	for i, r := range rows {
		scope[i] = r.VikunjaID
	}
	gordon, err := gordonIDs(ctx, tx, append(scope, relationIDs(rels)...))
	if err != nil {
		return err
	}
	edges := gordonEdges(gordon, rels)
	scoped := make([]int64, 0, len(scope))
	for _, v := range scope {
		scoped = append(scoped, gordon[v])
	}
	var tasks, others []int64
	var kinds []string
	for _, e := range edges {
		tasks, kinds, others = append(tasks, e.task), append(kinds, string(e.kind)), append(others, e.other)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM task_relations r
		WHERE (r.task_id = ANY($1) OR r.other_id = ANY($1))
			AND NOT EXISTS (SELECT 1 FROM tasks g WHERE g.id IN (r.task_id, r.other_id) AND g.vikunja_id IS NULL)
			AND (r.task_id, r.kind, r.other_id) NOT IN
				(SELECT * FROM unnest($2::bigint[], $3::text[], $4::bigint[]))`,
		scoped, tasks, kinds, others); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO task_relations (task_id, kind, other_id)
		SELECT * FROM unnest($1::bigint[], $2::text[], $3::bigint[]) ON CONFLICT DO NOTHING`,
		tasks, kinds, others)
	return err
}

func relationIDs(rels []TaskRelation) []int64 {
	out := make([]int64, 0, 2*len(rels))
	for _, r := range rels {
		out = append(out, r.Task, r.Other)
	}
	return out
}

// gordonIDs maps the Vikunja ids that have a task row to its Gordon id.
func gordonIDs(ctx context.Context, tx pgx.Tx, vikunja []int64) (map[int64]int64, error) {
	rows, err := tx.Query(ctx, `SELECT vikunja_id, id FROM tasks WHERE vikunja_id = ANY($1)`, vikunja)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	var v, g int64
	_, err = pgx.ForEachRow(rows, []any{&v, &g}, func() error {
		out[v] = g
		return nil
	})
	return out, err
}

// gordonEdges are rels by Gordon id, each once, sorted: a relation naming
// a task without a row or relating a task to itself is dropped, and a
// related pair is stored with the lower id first.
func gordonEdges(gordon map[int64]int64, rels []TaskRelation) []edge {
	seen := map[edge]bool{}
	var out []edge
	for _, r := range rels {
		t, okT := gordon[r.Task]
		o, okO := gordon[r.Other]
		if !okT || !okO || t == o {
			continue
		}
		if r.Kind == RelationRelated && t > o {
			t, o = o, t
		}
		e := edge{task: t, kind: r.Kind, other: o}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b edge) int {
		return cmp.Or(cmp.Compare(a.task, b.task), cmp.Compare(a.kind, b.kind), cmp.Compare(a.other, b.other))
	})
	return out
}

// CloseTasks sets the status of the open rows of the given Vikunja tasks
// (none with an empty list) to status, a closed one, and returns how many
// changed: a row already closed keeps its status, which Gordon's
// decision of the close set.
func (s *Store) CloseTasks(ctx context.Context, vikunjaIDs []int64, status TaskStatus) (int, error) {
	if !slices.Contains(closedStatuses, string(status)) {
		return 0, fmt.Errorf("close tasks: %q is not a closed status", status)
	}
	if len(vikunjaIDs) == 0 {
		return 0, nil
	}
	var n int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tasks SET status = $2, updated_at = now()
			WHERE vikunja_id = ANY($1) AND status <> ALL($3)`, vikunjaIDs, string(status), closedStatuses)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		return fireWakesOf(ctx, tx, vikunjaIDs)
	})
	return n, err
}

// syncedIDs are the rows' Vikunja ids.
func syncedIDs(rows []TaskRow) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.VikunjaID
	}
	return out
}

// OpenTasks are the Vikunja ids of the task rows not done nor won't do,
// ascending, but for the archived ones and those without a Vikunja task
// (nothing to read back from Vikunja): the import archives the tasks of
// projects Gordon does not route as they are, which the sync would
// otherwise close as moved out.
func (s *Store) OpenTasks(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT vikunja_id FROM tasks WHERE status <> ALL($1) AND archived_at IS NULL
			AND vikunja_id IS NOT NULL
		ORDER BY vikunja_id`, closedStatuses)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// TaskByKey reads the task row whose task key is key (TaskRow.Key), with
// its Gordon id; pgx.ErrNoRows when it has none.
func (s *Store) TaskByKey(ctx context.Context, key int64) (int64, TaskRow, error) {
	var id int64
	r := TaskRow{Key: key}
	var status, mode, origin string
	err := s.pool.QueryRow(ctx, `SELECT id, coalesce(vikunja_id, 0), project, title, status, mode, coalesce(agent, ''),
			coalesce(effort, ''), flag_local, flag_manual_steps, flag_fix_suggestions, coalesce(origin, '')
		FROM tasks WHERE task_key = $1`, key).
		Scan(&id, &r.VikunjaID, &r.Project, &r.Title, &status, &mode, &r.Agent, &r.Effort, &r.Local, &r.ManualSteps,
			&r.FixSuggestions, &origin)
	r.Status, r.Mode, r.Origin = TaskStatus(status), TaskMode(mode), TaskOrigin(origin)
	return id, r, err
}

// TaskByID reads the task row of Gordon task id; ErrNoTask when there is
// none.
func (s *Store) TaskByID(ctx context.Context, id int64) (TaskRow, error) {
	var r TaskRow
	var status, mode, origin string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(vikunja_id, 0), task_key, project, title, status, mode,
			coalesce(agent, ''), coalesce(effort, ''), flag_local, flag_manual_steps, flag_fix_suggestions, coalesce(origin, '')
		FROM tasks WHERE id = $1`, id).
		Scan(&r.VikunjaID, &r.Key, &r.Project, &r.Title, &status, &mode, &r.Agent, &r.Effort, &r.Local, &r.ManualSteps,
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
	rows, err := s.pool.Query(ctx, `SELECT r.kind, t.id, coalesce(t.vikunja_id, 0), t.task_key, t.project, t.title, t.status, t.mode,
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
		err := row.Scan(&kind, &t.ID, &t.Row.VikunjaID, &t.Row.Key, &t.Row.Project, &t.Row.Title, &status, &mode,
			&t.Row.Agent, &t.Row.Effort, &t.Row.Local, &t.Row.ManualSteps, &t.Row.FixSuggestions, &origin)
		t.Kind, t.Row.Status, t.Row.Mode = RelatedKind(kind), TaskStatus(status), TaskMode(mode)
		t.Row.Origin = TaskOrigin(origin)
		return t, err
	})
}
