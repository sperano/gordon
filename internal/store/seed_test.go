package store

// Test seeding: SeedTasks writes task rows under the Gordon ids a test
// names (TaskRow.Key), so a test sets up the rows a decision then reads.
// Gordon itself never writes a task this way: its rows take their ids
// from the sequence.

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// taskSyncLock serializes SeedTasks: two passes replacing the same
// tasks' relations at once could each delete what the other inserts.
const taskSyncLock = "gordon-task-seed"

// seedTaskKeyOffset is added to a seeded row's id to give its task_key,
// as storetest.StaleTaskKeyOffset (which this package cannot import):
// only the previous release's receivers read task_key, so a row whose
// key differs from its id catches a query of this release that still
// does.
const seedTaskKeyOffset int64 = 1 << 40

// SeedTasks upserts rows (the last row of a task key wins; an existing
// row keeps its status, a new one takes the row's or the backlog) and makes
// rels the whole set of relations touching those tasks: every other one
// touching them is deleted, except one with a task Gordon created (it has
// a create key) at either end, which is kept. A relation naming a task
// without a row is skipped. It returns how many task rows it inserted or changed.
func (s *Store) SeedTasks(ctx context.Context, rows []TaskRow, rels []TaskRelation) (int, error) {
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

// lastPerTask keeps each task key's last row, in first-seen order.
func lastPerTask(rows []TaskRow) []TaskRow {
	at := map[int64]int{}
	var out []TaskRow
	for _, r := range rows {
		if i, ok := at[r.Key]; ok {
			out[i] = r
			continue
		}
		at[r.Key] = len(out)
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

// upsertTasks inserts the rows of new tasks, an empty status the backlog
// and an empty agent or effort inheriting their project's settings (NULL
// when it has none), the manual-steps flag also set by pending post-merge
// steps, then updates the existing ones but for their status, which
// Gordon's decisions own (route.StatusChange): there an empty agent,
// effort or origin keeps the row's and an origin is not undone, and a cores or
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
			(id, task_key, project, title, status, mode, agent, effort, flag_local, flag_manual_steps,
				flag_fix_suggestions, cores, memory, description, flag_auto_merge, origin)
		OVERRIDING SYSTEM VALUE
		SELECT v, v + $16::bigint, p, ti, s, m, coalesce(nullif(a, ''), ps.default_agent), coalesce(nullif(e, ''), ps.default_effort),
			l, `+manualSteps("u.s")+`, coalesce(ps.fix_suggestions, $15), c, mem, d, am, o
		FROM `+taskColumns+` LEFT JOIN project_settings ps ON ps.project = u.p
		WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = u.v)
		ORDER BY ord
		ON CONFLICT (id) DO NOTHING`, append(args, DefaultFixSuggestions, seedTaskKeyOffset)...)
	if err != nil {
		return 0, err
	}
	updated, err := tx.Exec(ctx, `UPDATE tasks t SET project = u.p, title = u.ti, mode = u.m,
			agent = coalesce(nullif(u.a, ''), t.agent), effort = coalesce(nullif(u.e, ''), t.effort),
			flag_local = u.l, flag_manual_steps = `+manualSteps("t.status")+`,
			cores = coalesce(t.cores, u.c), memory = coalesce(t.memory, u.mem), archived_at = NULL,
			description = coalesce(t.description, u.d), flag_auto_merge = u.am,
			origin = coalesce(u.o, t.origin), updated_at = now()
		FROM `+taskColumns+`
		WHERE t.id = u.v
			AND (t.project, t.title, t.mode, t.agent, t.effort, t.flag_local, t.flag_manual_steps, t.cores, t.memory,
				t.archived_at, t.description, t.flag_auto_merge, t.origin)
			IS DISTINCT FROM (u.p, u.ti, u.m, coalesce(nullif(u.a, ''), t.agent),
				coalesce(nullif(u.e, ''), t.effort), u.l, `+manualSteps("t.status")+`, coalesce(t.cores, u.c),
				coalesce(t.memory, u.mem), NULL::timestamptz, coalesce(t.description, u.d), u.am,
				coalesce(u.o, t.origin))`, args...)
	if err != nil {
		return 0, err
	}
	return int(inserted.RowsAffected() + updated.RowsAffected()), nil
}

// taskArgs are rows as taskColumns' arrays, $1 to $14.
func taskArgs(rows []TaskRow) []any {
	var (
		ids                                    []int64
		projects, titles, statuses, modes, ags []string
		efforts, cores, memories, origins      []string
		locals, manuals, autoMerges            []bool
		descriptions                           []*string
	)
	for _, r := range rows {
		ids, projects, titles = append(ids, r.Key), append(projects, r.Project), append(titles, r.Title)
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
// lacks and inserts the ones they lack. A relation to a task Gordon
// created (it has a create key) is never deleted.
func replaceRelations(ctx context.Context, tx pgx.Tx, rows []TaskRow, rels []TaskRelation) error {
	scope := make([]int64, len(rows))
	for i, r := range rows {
		scope[i] = r.Key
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
			AND NOT EXISTS (SELECT 1 FROM tasks g WHERE g.id IN (r.task_id, r.other_id) AND g.create_key IS NOT NULL)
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

// gordonIDs maps the ids that have a task row to themselves.
func gordonIDs(ctx context.Context, tx pgx.Tx, keys []int64) (map[int64]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id, id FROM tasks WHERE id = ANY($1)`, keys)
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

// CloseSeeded sets the status of the open rows of the given task keys
// (none with an empty list) to status, a closed one, and returns how many
// changed: a row already closed keeps its status, which Gordon's
// decision of the close set.
func (s *Store) CloseSeeded(ctx context.Context, keys []int64, status TaskStatus) (int, error) {
	if !slices.Contains(closedStatuses, string(status)) {
		return 0, fmt.Errorf("close tasks: %q is not a closed status", status)
	}
	if len(keys) == 0 {
		return 0, nil
	}
	var n int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tasks SET status = $2, updated_at = now()
			WHERE id = ANY($1) AND status <> ALL($3)`, keys, string(status), closedStatuses)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		return fireWakesOf(ctx, tx, keys)
	})
	return n, err
}

// syncedIDs are the rows' task keys.
func syncedIDs(rows []TaskRow) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.Key
	}
	return out
}
