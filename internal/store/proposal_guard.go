package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
)

// An agent's subtask starts only once the owner approved it. The router
// refuses a start of one it reads as proposed or rejected
// (route.ReasonProposalNotApproved), and a chain spares the proposals it
// reads; the commit checks again, in the transaction that records the
// starts and runs, so a read that missed the proposal (a failed or
// earlier read) starts nothing: refuseProposalStarts drops a schedule's
// start of one, refuseUnapprovedRuns a start run of one. A proposal only
// ever leaves proposed (to approved or rejected) and an approved one with
// a task never goes back, so a state read here as approved stays so; one
// read as proposed and approved meanwhile is started by the requeue the
// owner's go queues.

// unapprovedOf maps those of the tasks ids that are agents'
// subtasks the owner has not approved to their proposal's state.
func unapprovedOf(ctx context.Context, tx pgx.Tx, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT subtask, state FROM agent_subtasks
		WHERE subtask = ANY($1) AND state <> $2`, ids, route.ProposalApproved)
	if err != nil {
		return nil, err
	}
	var id int64
	var state string
	_, err = pgx.ForEachRow(rows, []any{&id, &state}, func() error {
		out[id] = state
		return nil
	})
	return out, err
}

// refuseProposalStarts drops the family's starts of agents' subtasks the
// owner has not approved (route.RefuseProposalStarts).
func refuseProposalStarts(ctx context.Context, tx pgx.Tx, fd *route.FamilyDecision) error {
	refused, err := unapprovedOf(ctx, tx, fd.StartIDs())
	if err == nil {
		route.RefuseProposalStarts(fd, refused)
	}
	return err
}

// refuseUnapprovedRuns refuses the decision's start runs of agents'
// subtasks the owner has not approved (route.RefuseUnapprovedRuns).
func refuseUnapprovedRuns(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	refused, err := unapprovedOf(ctx, tx, route.StartRunTasks(*dec))
	if err == nil {
		route.RefuseUnapprovedRuns(dec, refused)
	}
	return err
}
