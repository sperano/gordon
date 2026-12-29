package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
)

// recordPlanKept records a decision's keep (route.PlanKeep) in its
// transaction, while its revision is still the task's latest and none
// is approved; else it turns the decision, in place, into the refusal
// the router would now decide (route.ReasonPlanApproved, refused, or
// route.ReasonPlanChanged), with none of its writes.
func recordPlanKept(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	k := dec.PlanKept
	if k == nil {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE task_plans SET kept_revision = $2, kept_by = $3, kept_at = now(),
			updated_at = now()
		WHERE task_id = $1 AND latest = $2 AND approved_revision IS NULL`, k.Task, k.Revision, k.By)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var approved bool
	err = tx.QueryRow(ctx, `SELECT approved_revision IS NOT NULL FROM task_plans WHERE task_id = $1`,
		k.Task).Scan(&approved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	dec.PlanKept, dec.Planning = nil, nil
	if approved {
		refuseSubtasks(dec, route.Ignore, route.ReasonPlanApproved)
		return nil
	}
	refuseSubtasks(dec, route.Stale, route.ReasonPlanChanged)
	return nil
}
