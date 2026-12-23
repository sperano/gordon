package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// UsageWindow is what a usage report covers: what happened from Since
// (inclusive) to Until (exclusive), in one project or, with Project "",
// in all of them.
type UsageWindow struct {
	Since   time.Time
	Until   time.Time
	Project string
	// MaxEntryRows caps UsageReport.Entries, the largest counts first.
	MaxEntryRows int
}

// UsageReport aggregates how Gordon was used in a window: counts,
// durations and costs only, never a title, body or comment.
type UsageReport struct {
	// Tasks are the tasks created in the window, by project, mode and
	// status now (UsageDeleted for a deleted one).
	Tasks []UsageTaskCount
	// Entries are the transcript entries recorded in the window (the
	// retired import's historical ones left out), by project, kind and
	// detail; a kind whose detail is free text (a created task's title)
	// counts under an empty detail.
	Entries []UsageEntryCount
	// EntriesTruncated is set when more groups than MaxEntryRows exist.
	EntriesTruncated bool
	// Runs are the runs that ended in the window, by project, variant
	// and outcome, with how long they ran.
	Runs []UsageRunCount
	// Merges are the tasks whose first merged pull request event falls
	// in the window, by project, with what it took to get there.
	Merges []UsageMergeCount
	// Statuses are the time tasks spent in each status, by project.
	Statuses []UsageStatusCount
	// PageViews are the web app's page views of the window's UTC days,
	// by route pattern; none for a window of one project.
	PageViews []UsagePageViewCount
	// Costs are the streams of Runs' generations and of Merges' tasks,
	// for runcost to sum.
	Costs UsageCosts
}

// UsageDeleted is a deleted task's status in UsageReport.Tasks.
const UsageDeleted = "deleted"

// UsageTaskCount is a count of tasks.
type UsageTaskCount struct {
	Project string
	Mode    string
	Status  string
	Count   int
}

// UsageEntryCount is a count of transcript entries.
type UsageEntryCount struct {
	Project string
	Kind    string
	Detail  string
	Count   int
}

// UsageRunCount is a count of ended runs and the median and 90th
// percentile of their durations in seconds, from their start event to
// their end event; nil when none of them has a start event since the
// same run's previous end.
type UsageRunCount struct {
	Project       string
	Variant       string
	Outcome       string
	Count         int
	MedianSeconds *float64
	P90Seconds    *float64
}

// UsageMergeCount is a project's merged tasks: the medians, per task,
// of the time from its creation to its first merge, of the runs started
// and the review verdicts and owner messages recorded until then, and
// how many got at least one blocking verdict.
type UsageMergeCount struct {
	Project              string
	Merged               int
	MedianSecondsToMerge float64
	MedianRuns           float64
	MedianReviews        float64
	MedianOwnerMessages  float64
	WithBlocking         int
}

// usageDetailKinds are the transcript kinds whose detail is a fixed
// vocabulary (a command, a notice kind, a verdict, a pull request, run,
// step or subtask event, an ask's status): the others' detail (a created
// task's title) is free text, never reported.
const usageDetailKinds = `('owner_message', 'agent_reply', 'notice', 'review_verdict', 'pr_event', 'run_event',
	'command', 'step', 'subtask_event')`

// Values of transcript details the report keys on (transcript's
// PRMerged and VerdictBlocking, the run events of transcript_run_event).
const (
	usagePRMerged        = "merged"
	usageVerdictBlocking = "blocking"
	usageRunStarted      = "started"
)

// UsageReport reads the usage report of w from one snapshot.
func (s *Store) UsageReport(ctx context.Context, w UsageWindow) (UsageReport, error) {
	var r UsageReport
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var err error
			if r.Tasks, err = usageTasks(ctx, tx, w); err != nil {
				return err
			}
			if r.Entries, err = usageEntries(ctx, tx, w); err != nil {
				return err
			}
			if len(r.Entries) > w.MaxEntryRows {
				r.Entries, r.EntriesTruncated = r.Entries[:w.MaxEntryRows], true
			}
			if r.Runs, err = usageRuns(ctx, tx, w); err != nil {
				return err
			}
			if r.Merges, err = usageMerges(ctx, tx, w); err != nil {
				return err
			}
			if r.Statuses, err = usageStatuses(ctx, tx, w); err != nil {
				return err
			}
			if r.PageViews, err = usagePageViews(ctx, tx, w); err != nil {
				return err
			}
			r.Costs, err = usageCosts(ctx, tx, w)
			return err
		})
	if err != nil {
		return UsageReport{}, err
	}
	return r, nil
}

func usageTasks(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageTaskCount, error) {
	rows, err := tx.Query(ctx, `SELECT project, mode,
			CASE WHEN deleted_at IS NOT NULL THEN '`+UsageDeleted+`' ELSE status END AS state, count(*)
		FROM tasks WHERE created_at >= $1 AND created_at < $2 AND ($3 = '' OR project = $3)
		GROUP BY project, mode, state ORDER BY project, mode, state`, w.Since, w.Until, w.Project)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageTaskCount, error) {
		var c UsageTaskCount
		return c, r.Scan(&c.Project, &c.Mode, &c.Status, &c.Count)
	})
}

// usageEntries reads one group more than MaxEntryRows, which tells the
// caller the list was cut.
func usageEntries(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageEntryCount, error) {
	rows, err := tx.Query(ctx, `SELECT t.project, e.kind,
			CASE WHEN e.kind IN `+usageDetailKinds+` THEN e.detail ELSE '' END AS d, count(*) AS n
		FROM transcript_entries e JOIN tasks t ON t.id = e.task_key
		WHERE e.at >= $1 AND e.at < $2 AND NOT e.historical AND ($3 = '' OR t.project = $3)
		GROUP BY t.project, e.kind, d ORDER BY n DESC, t.project, e.kind, d LIMIT $4`,
		w.Since, w.Until, w.Project, w.MaxEntryRows+1)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageEntryCount, error) {
		var c UsageEntryCount
		return c, r.Scan(&c.Project, &c.Kind, &c.Detail, &c.Count)
	})
}

// usageRuns pairs each run end event in the window with the latest start
// event of the same run (its name) since that run's previous end: a
// restarted run's every generation counts once, and a generation that
// ended without starting (stopped while queued) has no duration rather
// than one timed from an earlier generation's start.
func usageRuns(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageRunCount, error) {
	rows, err := tx.Query(ctx, `SELECT t.project, f.author, f.detail, count(*),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM f.at - s.at)),
			percentile_cont(0.9) WITHIN GROUP (ORDER BY extract(epoch FROM f.at - s.at))
		FROM transcript_entries f JOIN tasks t ON t.id = f.task_key
		LEFT JOIN LATERAL (SELECT max(x.at) AS at FROM transcript_entries x
			WHERE x.task_key = f.task_key AND x.kind = 'run_event' AND x.ref = f.ref
				AND x.detail = $4 AND x.at <= f.at
				AND x.at > coalesce((SELECT max(y.at) FROM transcript_entries y
					WHERE y.task_key = f.task_key AND y.kind = 'run_event' AND y.ref = f.ref
						AND y.detail NOT IN ($4, 'queued') AND y.at < f.at), '-infinity')) s ON true
		WHERE f.kind = 'run_event' AND f.detail <> $4 AND f.detail <> 'queued'
			AND f.at >= $1 AND f.at < $2 AND ($3 = '' OR t.project = $3)
		GROUP BY t.project, f.author, f.detail ORDER BY t.project, f.author, f.detail`,
		w.Since, w.Until, w.Project, usageRunStarted)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageRunCount, error) {
		var c UsageRunCount
		return c, r.Scan(&c.Project, &c.Variant, &c.Outcome, &c.Count, &c.MedianSeconds, &c.P90Seconds)
	})
}

func usageMerges(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageMergeCount, error) {
	rows, err := tx.Query(ctx, `WITH m AS (
			SELECT task_key, min(at) AS at FROM transcript_entries
			WHERE kind = 'pr_event' AND detail = $4 GROUP BY task_key
			HAVING min(at) >= $1 AND min(at) < $2
		)
		SELECT t.project, count(*),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM m.at - t.created_at)),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY v.runs),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY v.reviews),
			percentile_cont(0.5) WITHIN GROUP (ORDER BY v.owner),
			count(*) FILTER (WHERE v.blocking > 0)
		FROM m JOIN tasks t ON t.id = m.task_key
		CROSS JOIN LATERAL (SELECT
				count(*) FILTER (WHERE x.kind = 'run_event' AND x.detail = $5) AS runs,
				count(*) FILTER (WHERE x.kind = 'review_verdict') AS reviews,
				count(*) FILTER (WHERE x.kind = 'review_verdict' AND x.detail = $6) AS blocking,
				count(*) FILTER (WHERE x.kind = 'owner_message') AS owner
			FROM transcript_entries x WHERE x.task_key = m.task_key AND x.at <= m.at) v
		WHERE $3 = '' OR t.project = $3
		GROUP BY t.project ORDER BY t.project`,
		w.Since, w.Until, w.Project, usagePRMerged, usageRunStarted, usageVerdictBlocking)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageMergeCount, error) {
		var c UsageMergeCount
		return c, r.Scan(&c.Project, &c.Merged, &c.MedianSecondsToMerge, &c.MedianRuns, &c.MedianReviews,
			&c.MedianOwnerMessages, &c.WithBlocking)
	})
}
