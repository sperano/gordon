package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

const alertTaskNotice = "alert-triage-task"

// linkAlertTask records work for a batch's causes, not an assertion that
// this particular run filed it. The cause key is the same contract the
// alert pass uses to find existing work. A regression belongs to the
// latest batch for that cause, never all its earlier batches.
func linkAlertTask(ctx context.Context, tx pgx.Tx, id int64) error {
	var description, author string
	var createdAt time.Time
	err := tx.QueryRow(ctx, `SELECT coalesce(t.description, ''), l.created_by, t.created_at
      FROM tasks t JOIN task_labels l ON l.task_id = t.id AND l.title = 'cluster-triage'
      WHERE t.id = $1 AND t.deleted_at IS NULL`, id).Scan(&description, &author, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ids, err := matchingAlertBatches(ctx, tx, id, description, createdAt)
	if err != nil {
		return err
	}
	for _, batch := range ids {
		if _, err := writeEdge(ctx, tx, min(id, batch), RelationRelated, max(id, batch), false); err != nil {
			return err
		}
		if _, err := recordAlertNotice(ctx, tx, author, AlertNotice{
			Task: batch, Kind: alertTaskNotice, Key: fmt.Sprintf("gordon/alert-triage-task/%d/%d", batch, id),
			Body: fmt.Sprintf("Triage task for this batch: [task %d](/tasks/%d).", id, id),
		}); err != nil {
			return err
		}
	}
	return nil
}

var alertCauseTokens = regexp.MustCompile(`[` + keyChars + `]+`)

// matchingAlertBatches uses whole cause keys, deduplicating and sorting
// batches so relations and transcript locks are taken in a stable order.
func matchingAlertBatches(ctx context.Context, tx pgx.Tx, id int64, description string, createdAt time.Time) ([]int64, error) {
	causes := alertCauseTokens.FindAllString(description, -1)
	if len(causes) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT b.task_id
      FROM unnest($1::text[]) AS c(cause)
      CROSS JOIN LATERAL (
        SELECT ab.task_id FROM alert_batches ab
        WHERE ab.causes @> ARRAY[c.cause] AND ab.task_id IS NOT NULL
          AND ab.created_at <= $2 AND ab.task_id <> $3
          AND EXISTS (SELECT 1 FROM tasks bt WHERE bt.id = ab.task_id)
        ORDER BY ab.created_at DESC, ab.id DESC LIMIT 1
      ) b ORDER BY b.task_id`, causes, createdAt, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
