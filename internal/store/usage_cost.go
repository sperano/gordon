package store

import (
	"context"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// UsageGeneration is a run generation that ended in a usage window (one
// run end event, as UsageRunCount counts them) and the streams of its
// Kelos Tasks, by Task UID; none when no stream is held (never followed,
// or past the run event retention).
type UsageGeneration struct {
	Project  string
	Variant  string
	Outcome  string
	TaskUIDs []string
}

// UsageMergedStreams is a task first merged in a usage window (one of
// UsageMergeCount's) and the streams of its runs that ended until that
// merge, by Task UID.
type UsageMergedStreams struct {
	Project  string
	TaskID   int64
	TaskUIDs []string
}

// UsageCosts is what the usage report reads to cost its runs and
// merges: the generations and merged tasks with their streams, and those
// streams (oldest first, each Run cut to its runner and each attempt
// without its body) with the usage of their attempts, as TaskUsageView
// holds a task's.
type UsageCosts struct {
	Generations []UsageGeneration
	Merged      []UsageMergedStreams
	Streams     []RunStreamView
	Usage       []AttemptUsage
}

// usageStreamEnd attributes each task stream to the run end event that
// ends its generation, so no stream counts twice: the first end event of
// its run (task and run name) at or after the latest start event at or
// before the stream's creation. A stream is created only once its run's
// Task exists, after that start, and possibly after the end when its
// follower came late; a stream with no start before it, or whose
// generation has no end before the run's next start, is attributed to
// none.
var usageStreamEnd = `stream_end AS (
		SELECT rs.task_uid, e.id AS end_id
		FROM run_streams rs
		CROSS JOIN LATERAL (SELECT max(x.at) AS at FROM transcript_entries x
			WHERE x.task_key = rs.task_key AND x.kind = 'run_event' AND x.ref = rs.run_name
				AND x.detail = '` + usageRunStarted + `' AND x.at <= rs.created_at) s
		CROSS JOIN LATERAL (SELECT y.id FROM transcript_entries y
			WHERE y.task_key = rs.task_key AND y.kind = 'run_event' AND y.ref = rs.run_name
				AND y.detail NOT IN ('` + usageRunStarted + `', 'queued') AND y.at >= s.at
				AND NOT EXISTS (SELECT 1 FROM transcript_entries z
					WHERE z.task_key = rs.task_key AND z.kind = 'run_event' AND z.ref = rs.run_name
						AND z.detail = '` + usageRunStarted + `' AND z.at > s.at AND z.at <= y.at)
			ORDER BY y.at, y.id LIMIT 1) e
		WHERE rs.task_key <> ` + strconv.Itoa(buildTaskKey) + `
	)`

// usageCosts reads w's UsageCosts in tx.
func usageCosts(ctx context.Context, tx pgx.Tx, w UsageWindow) (UsageCosts, error) {
	var c UsageCosts
	var err error
	if c.Generations, err = usageGenerations(ctx, tx, w); err != nil {
		return UsageCosts{}, err
	}
	if c.Merged, err = usageMergedStreams(ctx, tx, w); err != nil {
		return UsageCosts{}, err
	}
	var uids []string
	for _, g := range c.Generations {
		uids = append(uids, g.TaskUIDs...)
	}
	for _, m := range c.Merged {
		uids = append(uids, m.TaskUIDs...)
	}
	slices.Sort(uids)
	if c.Streams, err = usageStreams(ctx, tx, slices.Compact(uids)); err != nil {
		return UsageCosts{}, err
	}
	c.Usage, err = attemptUsage(ctx, tx, c.Streams)
	return c, err
}

// usageGenerations reads the run end events of w, as usageRuns counts
// them, each with its streams.
func usageGenerations(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageGeneration, error) {
	rows, err := tx.Query(ctx, `WITH `+usageStreamEnd+`
		SELECT f.id, t.project, f.author, f.detail, se.task_uid
		FROM transcript_entries f JOIN tasks t ON t.id = f.task_key
		LEFT JOIN stream_end se ON se.end_id = f.id
		WHERE f.kind = 'run_event' AND f.detail NOT IN ($4, 'queued')
			AND f.at >= $1 AND f.at < $2 AND ($3 = '' OR t.project = $3)
		ORDER BY t.project, f.author, f.detail, f.id, se.task_uid`,
		w.Since, w.Until, w.Project, usageRunStarted)
	if err != nil {
		return nil, err
	}
	var out []UsageGeneration
	var id, last int64
	var g UsageGeneration
	var uid *string
	_, err = pgx.ForEachRow(rows, []any{&id, &g.Project, &g.Variant, &g.Outcome, &uid}, func() error {
		if len(out) == 0 || id != last {
			out = append(out, UsageGeneration{Project: g.Project, Variant: g.Variant, Outcome: g.Outcome})
			last = id
		}
		if uid != nil {
			out[len(out)-1].TaskUIDs = append(out[len(out)-1].TaskUIDs, *uid)
		}
		return nil
	})
	return out, err
}

// usageMergedStreams reads the tasks usageMerges counts, each with the
// streams of its runs that ended until its first merge.
func usageMergedStreams(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageMergedStreams, error) {
	rows, err := tx.Query(ctx, `WITH `+usageStreamEnd+`, m AS (
			SELECT task_key, min(at) AS at FROM transcript_entries
			WHERE kind = 'pr_event' AND detail = $4 GROUP BY task_key
			HAVING min(at) >= $1 AND min(at) < $2
		)
		SELECT t.project, m.task_key, se.task_uid
		FROM m JOIN tasks t ON t.id = m.task_key
		LEFT JOIN (transcript_entries f JOIN stream_end se ON se.end_id = f.id)
			ON f.task_key = m.task_key AND f.kind = 'run_event' AND f.at <= m.at
		WHERE $3 = '' OR t.project = $3
		ORDER BY t.project, m.task_key, se.task_uid`,
		w.Since, w.Until, w.Project, usagePRMerged)
	if err != nil {
		return nil, err
	}
	var out []UsageMergedStreams
	var m UsageMergedStreams
	var uid *string
	_, err = pgx.ForEachRow(rows, []any{&m.Project, &m.TaskID, &uid}, func() error {
		if len(out) == 0 || out[len(out)-1].TaskID != m.TaskID {
			out = append(out, UsageMergedStreams{Project: m.Project, TaskID: m.TaskID})
		}
		if uid != nil {
			out[len(out)-1].TaskUIDs = append(out[len(out)-1].TaskUIDs, *uid)
		}
		return nil
	})
	return out, err
}

// usageStreamColumns are runStreamColumns, the Run cut to its runner:
// the report costs a stream from its usage events, its attempt ids and
// its runner alone, so it holds none of the Run's other fields.
const usageStreamColumns = `task_uid, run_name, task_key,
	CASE WHEN run IS NOT NULL THEN json_build_object('runner', run->'runner')::text END,
	events, dropped, source_dropped, ended, created_at, updated_at`

// usageStreams reads streams uids, each with its attempt ids (no body:
// a cost reads none, and the window can hold a year of streams), oldest
// first.
func usageStreams(ctx context.Context, tx pgx.Tx, uids []string) ([]RunStreamView, error) {
	rows, err := tx.Query(ctx, `SELECT `+usageStreamColumns+` FROM run_streams WHERE task_uid = ANY($1)
		ORDER BY created_at, task_uid`, uids)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunStreamView, error) {
		return scanRunStream(r)
	})
	if err != nil {
		return nil, err
	}
	return out, attachAttemptIDs(ctx, tx, out)
}

// attachAttemptIDs reads the attempt ids of streams in tx, in one query,
// each attempt without its body.
func attachAttemptIDs(ctx context.Context, tx pgx.Tx, streams []RunStreamView) error {
	index := make(map[string]int, len(streams))
	uids := make([]string, len(streams))
	for i, v := range streams {
		index[v.TaskUID] = i
		uids[i] = v.TaskUID
	}
	rows, err := tx.Query(ctx, `SELECT task_uid, attempt_id FROM run_attempts
		WHERE task_uid = ANY($1) ORDER BY task_uid, attempt_id`, uids)
	if err != nil {
		return err
	}
	var uid, id string
	_, err = pgx.ForEachRow(rows, []any{&uid, &id}, func() error {
		i := index[uid]
		streams[i].Attempts = append(streams[i].Attempts, RunAttempt{ID: id})
		return nil
	})
	return err
}
