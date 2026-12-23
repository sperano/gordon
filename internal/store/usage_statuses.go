package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// UsageStatusCount is a project's time in one status: the periods in
// it that ended in the window (the task left the status), with the
// median and 90th percentile of their durations in seconds, and the
// tasks in it now, with the median of how long they have been in it at
// the window's end. A duration or age is known only when the period's
// start is recorded (task_status_changes began with its migration); the
// percentiles are over the known ones, nil when none is.
type UsageStatusCount struct {
	Project          string
	Status           string
	Ended            int
	MedianSeconds    *float64
	P90Seconds       *float64
	Current          int
	MedianAgeSeconds *float64
}

// usageStatusesQuery pairs each status change in the window that left a
// status with the task's previous change, which entered it (the order
// of a task's changes: their time, then their id, as one transaction's
// share a time), and joins, per project and status, the open tasks in a
// status now (neither deleted nor a chat), aged from their latest
// change when that change entered the status they are in. A closed
// task (closedStatuses) is not counted as in its status: it waits for
// nothing, its age only how long ago it closed.
const usageStatusesQuery = `WITH c AS (
		SELECT task_id, from_status, at, lag(at) OVER (PARTITION BY task_id ORDER BY at, id) AS since
		FROM task_status_changes
		WHERE task_id IN (SELECT task_id FROM task_status_changes WHERE at >= $1 AND at < $2)
	), ended AS (
		SELECT t.project, c.from_status AS status, count(*) AS n,
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM c.at - c.since)) AS median,
			percentile_cont(0.9) WITHIN GROUP (ORDER BY extract(epoch FROM c.at - c.since)) AS p90
		FROM c JOIN tasks t ON t.id = c.task_id
		WHERE c.from_status IS NOT NULL AND c.at >= $1 AND c.at < $2 AND ($3 = '' OR t.project = $3)
		GROUP BY t.project, c.from_status
	), open_now AS (
		SELECT t.project, t.status, count(*) AS n,
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM $2 - l.entered)) AS age
		FROM tasks t LEFT JOIN LATERAL (SELECT CASE WHEN x.to_status = t.status THEN x.at END AS entered
			FROM task_status_changes x WHERE x.task_id = t.id ORDER BY x.at DESC, x.id DESC LIMIT 1) l ON true
		WHERE t.deleted_at IS NULL AND t.status <> ALL($4) AND ` + notChatT + ` AND ($3 = '' OR t.project = $3)
		GROUP BY t.project, t.status
	)
	SELECT coalesce(e.project, n.project) AS p, coalesce(e.status, n.status) AS s, coalesce(e.n, 0), e.median,
		e.p90, coalesce(n.n, 0), n.age
	FROM ended e FULL JOIN open_now n ON n.project = e.project AND n.status = e.status
	ORDER BY p, s`

// usageStatuses reads the report's time per status.
func usageStatuses(ctx context.Context, tx pgx.Tx, w UsageWindow) ([]UsageStatusCount, error) {
	rows, err := tx.Query(ctx, usageStatusesQuery, w.Since, w.Until, w.Project, closedStatuses)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageStatusCount, error) {
		var c UsageStatusCount
		return c, r.Scan(&c.Project, &c.Status, &c.Ended, &c.MedianSeconds, &c.P90Seconds, &c.Current,
			&c.MedianAgeSeconds)
	})
}
