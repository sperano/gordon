package store

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/run"
)

// Responder is a run that answers a Vikunja task (run.TaskFamilies): one
// that has not finished, or one finished while its Task still exists (a
// cancelled run whose Task Kelos is still deleting, or one that ended).
type Responder struct {
	Name    string
	InboxID int64
	// Finished reports a run Gordon finished whose Task still exists: it
	// holds a new responder only while Kelos still runs that Task.
	Finished bool
	// Queued reports a run still waiting for its Task: submitting, with
	// its generation's submission still to run (pending, running or
	// ambiguous). A submitting run whose submission dead-lettered never
	// starts, so it holds nothing back.
	Queued bool
}

// TaskResponders lists the runs of Vikunja task task that answer it,
// unfinished or with their Task still existing, but the run except, the
// earliest generation first (its inbox row's id, then its name).
func (s *Store) TaskResponders(ctx context.Context, task int64, except string) ([]Responder, error) {
	families := make([]string, len(run.TaskFamilies))
	for i, f := range run.TaskFamilies {
		families[i] = string(f)
	}
	rows, err := s.pool.Query(ctx, `SELECT r.name, r.inbox_id, r.state = '`+runFinished+`',
			r.state = '`+runSubmitting+`' AND EXISTS (
				SELECT 1 FROM actions a WHERE a.inbox_id = r.inbox_id AND a.key = $4 || r.name
					AND a.state IN ('`+ActionPending+`', '`+ActionRunning+`', '`+ActionAmbiguous+`'))
		FROM runs r
		WHERE r.identity->>'task_id' = $1 AND r.family = ANY($2) AND r.name <> $3
			AND (r.state <> '`+runFinished+`' OR r.task_exists)
		ORDER BY r.inbox_id, r.name`, strconv.FormatInt(task, 10), families, except, submitKeyPrefix())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Responder, error) {
		var o Responder
		err := r.Scan(&o.Name, &o.InboxID, &o.Finished, &o.Queued)
		return o, err
	})
}
