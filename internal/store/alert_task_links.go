package store

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
)

const alertTaskNotice = "alert-triage-task"

// linkAlertTask records work for a batch's causes, not an assertion that
// this particular run filed it. The cause key is the same contract the
// alert pass uses to find existing work. A regression belongs to the
// latest batch for that cause, never all its earlier batches.
func linkAlertTask(ctx context.Context, tx pgx.Tx, id int64, t NewGordonTask) error {
	label := slices.IndexFunc(t.Labels, func(l TaskLabel) bool { return l.Title == route.ClusterTriageLabel })
	if label < 0 || t.Row.Description == nil {
		return nil
	}
	ids, err := matchingAlertBatches(ctx, tx, *t.Row.Description)
	if err != nil {
		return err
	}
	for _, batch := range ids {
		if _, err := writeEdge(ctx, tx, min(id, batch), RelationRelated, max(id, batch), false); err != nil {
			return err
		}
		if _, err := recordAlertNotice(ctx, tx, t.Labels[label].CreatedBy, AlertNotice{
			Task: batch, Kind: alertTaskNotice, Key: fmt.Sprintf("gordon/alert-triage-task/%d/%d", batch, id),
			Body: fmt.Sprintf("Triage task for this batch: [task %d](/tasks/%d).", id, id),
		}); err != nil {
			return err
		}
	}
	return nil
}

// matchingAlertBatches uses whole cause keys, deduplicating and sorting
// batches so relations and transcript locks are taken in a stable order.
func matchingAlertBatches(ctx context.Context, tx pgx.Tx, description string) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (cause) cause, b.task_id
  FROM alert_batches b CROSS JOIN LATERAL unnest(b.causes) cause
  WHERE b.task_id IS NOT NULL AND b.created_at <= now() AND position(cause in $1) > 0
  ORDER BY cause, b.created_at DESC, b.id DESC`, description)
	if err != nil {
		return nil, err
	}
	type match struct {
		cause string
		task  int64
	}
	matches, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (match, error) {
		var m match
		err := r.Scan(&m.cause, &m.task)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	batches := map[int64]bool{}
	for _, m := range matches {
		pattern := regexp.MustCompile(`(^|[^` + keyChars + `])` + regexp.QuoteMeta(m.cause) + `($|[^` + keyChars + `])`)
		if pattern.MatchString(description) {
			batches[m.task] = true
		}
	}
	ids := make([]int64, 0, len(batches))
	for batch := range batches {
		ids = append(ids, batch)
	}
	slices.Sort(ids)
	return ids, nil
}
