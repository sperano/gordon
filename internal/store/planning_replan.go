package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// Re-plans: a planning request's Session that finds its task filed in the
// wrong project moves it (move_task, a move carrying the request). The
// move's decision links the request to its move-task action
// (linkPlanningMove), and the move, once made, supersedes the request if
// still pending (route.PlanningReasonMoved: its Session's late reply is
// archived as superseded) and queues Gordon's own plan-now with the
// owner's text (event.ReplanCommand), which the new project's Session
// answers (replanMoved). An answered request is left for that plan-now
// to replace, as the owner's next plan-now would.

// SyntheticReplan is Gordon's own plan-now of a task its planning
// Session moved (the header's value).
const SyntheticReplan = "replan"

// linkPlanningMove links task's request request, still open
// (route.PlanningOpen), to the move-task action keyed move. A request the
// owner ended or replaced meanwhile is left: its move re-plans nothing.
func linkPlanningMove(ctx context.Context, tx pgx.Tx, task int64, request, move string) error {
	_, err := tx.Exec(ctx, `UPDATE task_planning SET move_action = $3
		WHERE task_id = $1 AND request = $2 AND state = ANY($4)`, task, request, move, route.PlanningOpen)
	if err != nil {
		return fmt.Errorf("linking task %d's planning request to its move: %w", task, err)
	}
	return nil
}

// replanMoved is the re-plan of task once the move-task action keyed move
// moved it, in the move's transaction, the task row locked: when its
// latest request is linked to move and still open, a pending one is
// superseded (route.PlanningReasonMoved), the link cleared, and Gordon's
// plan-now queued once (its delivery key) with the request's text. Any
// other request (none linked, or ended or replaced since) re-plans
// nothing.
func replanMoved(ctx context.Context, tx pgx.Tx, task int64, move string) error {
	var text string
	err := tx.QueryRow(ctx, `UPDATE task_planning SET move_action = '',
			reason = CASE WHEN state = ANY($4) THEN $5 ELSE reason END,
			updated_at = CASE WHEN state = ANY($4) THEN now() ELSE updated_at END,
			state = CASE WHEN state = ANY($4) THEN $6 ELSE state END
		WHERE task_id = $1 AND move_action = $2 AND state = ANY($3)
		RETURNING text`,
		task, move, route.PlanningOpen, route.PlanningPending, route.PlanningReasonMoved,
		route.PlanningSuperseded).Scan(&text)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("superseding task %d's moved planning request: %w", task, err)
	}
	d, err := syntheticCommand(event.ReplanCommand(task, move, text), SyntheticReplan)
	if err != nil {
		return err
	}
	_, err = enqueue(ctx, tx, []Delivery{d})
	return err
}
