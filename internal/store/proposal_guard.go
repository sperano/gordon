package store

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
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

// unapprovedOf maps those of the Vikunja tasks ids that are agents'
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
// owner has not approved: a proposed one's node waits for the go, a
// rejected one's is finished (its close as won't do pending), as the
// chain's plan marks them.
func refuseProposalStarts(ctx context.Context, tx pgx.Tx, fd *route.FamilyDecision) error {
	refused, err := unapprovedOf(ctx, tx, startIDs(fd))
	if err != nil || len(refused) == 0 {
		return err
	}
	var kept []route.Start
	for _, s := range fd.Starts {
		state, ok := refused[s.TaskID]
		switch {
		case !ok:
			kept = append(kept, s)
		case state == route.ProposalRejected:
			setNode(fd.Schedule, s.TaskID, route.NodeFinished)
		default:
			setNode(fd.Schedule, s.TaskID, route.NodeProposed)
		}
	}
	fd.Starts = kept
	if len(kept) == 0 && fd.Reason == "" {
		fd.Reason = route.ReasonChainWaiting
	}
	return nil
}

// refuseUnapprovedRuns turns each start family (run.AgentFamilies)
// whose run is of an agent's subtask the owner has not approved into the
// refusal route.ReasonProposalNotApproved, with no run and no write, and
// drops the decision's change of that task to running.
func refuseUnapprovedRuns(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	refused, err := unapprovedOf(ctx, tx, startRunTasks(*dec))
	if err != nil || len(refused) == 0 {
		return err
	}
	for i := range dec.Families {
		fd := &dec.Families[i]
		if slices.ContainsFunc(fd.Runs, func(rn route.Run) bool { return startRun(rn) && refused[rn.Identity.TaskID] != "" }) {
			fd.Outcome, fd.Reason, fd.Runs, fd.Actions = route.Ignore, route.ReasonProposalNotApproved, nil, nil
		}
	}
	if c := dec.StatusChange; c != nil && c.Status == route.StatusRunning && refused[c.TaskID] != "" {
		dec.StatusChange = nil
	}
	return nil
}

// startRun reports a run that starts a task's work: an implementation or
// discuss run (run.AgentFamilies), whichever family dispatches it (a
// start command's task-command family, or a queued start its blockers
// released).
func startRun(rn route.Run) bool { return slices.Contains(run.AgentFamilies, rn.Identity.Family) }

// startRunTasks are the Vikunja tasks of the decision's start runs.
func startRunTasks(dec route.Decision) []int64 {
	var out []int64
	for _, fd := range dec.Families {
		for _, rn := range fd.Runs {
			if id := rn.Identity.TaskID; startRun(rn) && id > 0 && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}
