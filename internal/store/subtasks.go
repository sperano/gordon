package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// subtasksLock serializes the subtask writes of one parent (its
// proposals, its owner's decisions, its wake requests), so the caps and
// the transitions are checked against every write before them. Its class
// keeps it apart from every other advisory lock.
const subtasksLock = `SELECT pg_advisory_xact_lock(hashtext('gordon/subtasks'), hashint8($1))`

// recordSubtasks writes a decision's subtask writes (route.SubtaskWrites)
// in its transaction, under the parent's lock, checking again what the
// router checked from a state another decision may have changed since: a
// create-subtasks past the cap, a wait with nothing left to wait for, or
// a go or no-go on proposals another command decided is turned, in
// place, into the refusal the router would now decide, with none of its
// writes.
func recordSubtasks(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	w := dec.Subtasks
	if w == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, subtasksLock, w.Parent); err != nil {
		return err
	}
	// The parent's row before its wake (decideProposals and recordWake
	// lock it; changeStatus then writes the row): the lock order every
	// path takes (subtask_wakes.go).
	if err := lockTaskRow(ctx, tx, w.Parent); err != nil {
		return err
	}
	if len(w.Proposals) > 0 {
		ok, err := insertProposals(ctx, tx, w)
		if err != nil || !ok {
			refuseSubtasks(dec, route.Reject, route.ReasonSubtaskCap)
			return err
		}
	}
	if w.Decide != nil {
		return decideProposals(ctx, tx, dec)
	}
	if w.WakeKey != "" {
		ok, err := recordWake(ctx, tx, w)
		if err != nil || !ok {
			refuseSubtasks(dec, route.Ignore, route.ReasonNothingToWaitFor)
			return err
		}
		// A request decided after its run ended (the row waiting on the
		// owner) leaves the task waiting for its subtasks instead.
		return resumeWaitingParent(ctx, tx, dec, w.Parent)
	}
	return nil
}

// refuseSubtasks turns the decision's command family into a refusal
// with no writes: the commit found the state the router read changed.
func refuseSubtasks(dec *route.Decision, o route.Outcome, reason string) {
	dec.Subtasks, dec.StatusChange, dec.Requeue = nil, nil, nil
	for i := range dec.Families {
		fd := &dec.Families[i]
		if fd.Family == run.TaskCommand {
			fd.Outcome, fd.Reason, fd.Actions, fd.Starts = o, reason, nil, nil
		}
	}
	dec.Outcome, dec.Reason = o, reason
}

// insertProposals records a create-subtasks' proposals, unless the
// parent's subtasks would pass route.MaxAgentSubtasksPerTask (ok false).
// A batch recorded already (its first key) is not recorded again.
func insertProposals(ctx context.Context, tx pgx.Tx, w *route.SubtaskWrites) (bool, error) {
	var have int
	var recorded bool
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(batch = $2), false)
		FROM agent_subtasks WHERE parent = $1`, w.Parent, w.Batch).Scan(&have, &recorded); err != nil {
		return false, err
	}
	switch {
	case recorded:
		return true, nil
	case have+len(w.Proposals) > route.MaxAgentSubtasksPerTask:
		return false, nil
	}
	for _, p := range w.Proposals {
		if _, err := tx.Exec(ctx, `INSERT INTO agent_subtasks
				(parent, key, batch, position, title, mode, state, blocked_by, standalone, cores, memory)
			VALUES ($1, $2, $3, $4, $5, $6, $7,
				ARRAY(SELECT id FROM agent_subtasks WHERE key = ANY($8::text[]) AND parent = $1 ORDER BY id), $9,
				nullif($10, ''), nullif($11, ''))
			ON CONFLICT (key) DO NOTHING`,
			w.Parent, p.Key, w.Batch, p.Position, p.Title, p.Mode, p.State, p.BlockedBy, p.Standalone,
			p.Cores, p.Memory); err != nil {
			return false, err
		}
	}
	return true, nil
}

// decideProposals makes the owner's go or no-go, each proposal once:
// only a proposal still proposed moves (a concurrent or repeated command
// moves none, and is a duplicate), and a no-go naming an approved one
// not linked to a task yet (route.AgentSubtask.Rejectable). A rejected
// subtask already created is
// closed as won't do (its actions queued with the decision's); one not
// created yet is never created, or closed by the action that created
// it (the link's row lock orders the two). The parent's pending wake is
// tried (rejected proposals settle),
// and a parent waiting on the owner with a pending wake and no proposal
// left runs again (the decision's status change, written and projected
// after this): it waits for its subtasks, as a chain under way does.
func decideProposals(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	w := dec.Subtasks
	state := route.ProposalRejected
	if w.Decide.Approve {
		state = route.ProposalApproved
	}
	ids := nonNilIDs(w.Decide.Proposals)
	rows, err := tx.Query(ctx, `UPDATE agent_subtasks SET state = $3, decided_by = $4, decided_at = now()
		WHERE parent = $1 AND (cardinality($2::bigint[]) = 0 OR id = ANY($2)) AND (state = 'proposed'
			OR $3 = 'rejected' AND state = 'approved' AND subtask IS NULL AND cardinality($2::bigint[]) > 0)
		RETURNING coalesce(subtask, 0)`, w.Parent, ids, state, w.Decide.By)
	if err != nil {
		return err
	}
	linked, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if len(linked) == 0 {
		refuseSubtasks(dec, route.Duplicate, route.ReasonProposalsDecided)
		return nil
	}
	if !w.Decide.Approve {
		if err := closeRejected(dec, linked); err != nil {
			return err
		}
	}
	fired, err := fireParentWake(ctx, tx, w.Parent)
	if err != nil || fired {
		return err
	}
	return resumeWaitingParent(ctx, tx, dec, w.Parent)
}

// closeRejected adds the close of each rejected subtask already created
// to the command's family, queued with the decision's actions.
func closeRejected(dec *route.Decision, subtasks []int64) error {
	i := slices.IndexFunc(dec.Families, func(fd route.FamilyDecision) bool { return fd.Family == run.TaskCommand })
	if i < 0 {
		return errors.New("subtask decision without its command family")
	}
	fd := &dec.Families[i]
	for _, s := range subtasks {
		if s != 0 {
			fd.Actions = append(fd.Actions, route.RejectedClose(s)...)
		}
	}
	return nil
}

// resumeWaitingParent sets the decision's status change of a parent
// waiting on the owner to running once no proposal of it waits and a
// wake of it is pending: after the owner's go, or a wake request
// decided once the run that asked for it ended. An archived parent,
// whose proposals the owner (or an ask for the owner) still decides,
// keeps its status (resumableParent): Gordon starts no run of it.
func resumeWaitingParent(ctx context.Context, tx pgx.Tx, dec *route.Decision, parent int64) error {
	var waking bool
	if err := tx.QueryRow(ctx, resumableParent, parent).Scan(&waking); err != nil {
		return err
	}
	if waking {
		dec.StatusChange = &route.StatusChange{TaskID: parent, Status: route.StatusRunning,
			From: []string{route.StatusWaitingOnYou}}
	}
	return nil
}

// waitingForSubtasks reports a task with a pending wake and no subtask
// proposal waiting for the owner's go: it waits for its subtasks. A
// standalone proposal waiting holds no wake back.
const waitingForSubtasks = `SELECT EXISTS (SELECT 1 FROM subtask_wakes WHERE parent = $1 AND state = 'pending')
	AND NOT EXISTS (SELECT 1 FROM agent_subtasks WHERE parent = $1 AND state = 'proposed' AND NOT standalone)`

// resumableParent reports a task waiting for its subtasks
// (waitingForSubtasks) that is not archived.
const resumableParent = waitingForSubtasks +
	` AND NOT EXISTS (SELECT 1 FROM tasks WHERE id = $1 AND archived_at IS NOT NULL)`

// nonNilIDs is ids, or an empty list for nil (a NULL array matches no
// cardinality test).
func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// ProposalLink is what the create-task action of an agent's subtask
// reads before creating it and learns when linking it.
type ProposalLink struct {
	// Parent is the subtask's parent; State the proposal's state;
	// Subtask the task linked (0 before).
	Parent  int64
	State   string
	Subtask int64
}

// ErrNoProposal is a create-task of an agent's subtask whose proposal
// the store does not hold.
var ErrNoProposal = errors.New("no such agent subtask proposal")

// Proposal reads the proposal keyed key.
func (s *Store) Proposal(ctx context.Context, key string) (ProposalLink, error) {
	var p ProposalLink
	err := s.pool.QueryRow(ctx, `SELECT parent, state, coalesce(subtask, 0) FROM agent_subtasks WHERE key = $1`,
		key).Scan(&p.Parent, &p.State, &p.Subtask)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNoProposal
	}
	return p, err
}

// ProposalSubtasks maps the keys of linked proposals to their tasks.
func (s *Store) ProposalSubtasks(ctx context.Context, keys []string) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, subtask FROM agent_subtasks WHERE key = ANY($1) AND subtask IS NOT NULL`,
		keys)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	var k string
	var id int64
	_, err = pgx.ForEachRow(rows, []any{&k, &id}, func() error {
		out[k] = id
		return nil
	})
	return out, err
}

// LinkProposal links the proposal keyed key to the task its create-task
// action created, once (a later link of another task is refused: one
// proposal, one task), and returns its state then: the action closes a
// rejected one. The link, a requeue of its parent (whose scheduler may
// start it: project is the parent's project) and a try of the
// parent's wake share one transaction; the link's row lock orders it
// against the owner's decision of the proposal.
func (s *Store) LinkProposal(ctx context.Context, key string, subtask, project int64) (ProposalLink, error) {
	var p ProposalLink
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE agent_subtasks SET subtask = coalesce(subtask, $2) WHERE key = $1
			RETURNING parent, state, subtask`, key, subtask).Scan(&p.Parent, &p.State, &p.Subtask)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoProposal
		case err != nil:
			return err
		case p.Subtask != subtask:
			return fmt.Errorf("proposal %s is linked to task %d, not %d", key, p.Subtask, subtask)
		}
		d, err := TaskUpdate(p.Parent, project, event.Synthetic{Requeue: proposalRequeuePrefix + key})
		if err != nil {
			return err
		}
		if _, err := enqueue(ctx, tx, []Delivery{d}); err != nil {
			return err
		}
		_, err = fireParentWake(ctx, tx, p.Parent)
		return err
	})
	return p, err
}

// proposalRequeuePrefix starts the requeue of a proposal's link, so each
// link queues one decision of its parent.
const proposalRequeuePrefix = "proposal/"

// AgentSubtasksOf reads what the router needs of a task's agent
// subtasks (route.State.AgentSubtasks): its proposals (its subtasks',
// then its standalone tasks'), whether it is itself a subtask, its own
// proposal's state, its pending wake and its fired wakes.
func (s *Store) AgentSubtasksOf(ctx context.Context, task int64) (route.AgentSubtasks, error) {
	var out route.AgentSubtasks
	items, err := agentSubtasks(ctx, s.pool, task)
	if err != nil {
		return out, err
	}
	out.Items, out.Tasks = splitProposals(items)
	var wake int64
	var members []int64
	var ownStandalone bool
	err = s.pool.QueryRow(ctx, `SELECT coalesce((SELECT state FROM agent_subtasks WHERE subtask = $1), ''),
			coalesce((SELECT standalone FROM agent_subtasks WHERE subtask = $1), false),
			coalesce((SELECT id FROM subtask_wakes WHERE parent = $1 AND state = 'pending'), 0),
			coalesce((SELECT members FROM subtask_wakes WHERE parent = $1 AND state = 'pending'), '{}'),
			coalesce((SELECT array_agg(id ORDER BY id) FROM subtask_wakes WHERE parent = $1 AND state = 'fired'), '{}')`,
		task).Scan(&out.Own, &ownStandalone, &wake, &members, &out.Fired)
	out.Nested = out.Own != "" && !ownStandalone
	if wake != 0 {
		out.Wake = &route.PendingWake{ID: wake, Members: members}
	}
	return out, err
}

// LatestTaskRun is the name of the task's (a Gordon id) most recently
// created active run of a task family (its agent runs, follow-ups and
// wakes), else its most recently created one, "" for none: what scopes
// an agent call's derived request id to the run that made it (a caller
// is active while it calls; one that ended may be older than another).
func (s *Store) LatestTaskRun(ctx context.Context, task int64) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `SELECT name FROM runs WHERE identity->>'task_id' = $1::bigint::text
		AND family = ANY($2) ORDER BY state <> $3 DESC, created_at DESC, name DESC LIMIT 1`,
		task, taskFamilyNames(), runFinished).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// OwnProposal is the proposal a task was created for: its id, its
// parent (a Gordon id), its state (a route.Proposal* state) and whether
// it is a standalone task an ask filed from the parent.
type OwnProposal struct {
	ID         int64
	Parent     int64
	State      string
	Standalone bool
}

// ProposalOf is the proposal task (a Gordon id) was created for, ID 0
// when it is neither an agent's subtask nor a standalone proposal.
func (s *Store) ProposalOf(ctx context.Context, task int64) (OwnProposal, error) {
	var p OwnProposal
	err := s.pool.QueryRow(ctx, `SELECT id, parent, state, standalone FROM agent_subtasks WHERE subtask = $1`, task).
		Scan(&p.ID, &p.Parent, &p.State, &p.Standalone)
	if errors.Is(err, pgx.ErrNoRows) {
		return OwnProposal{}, nil
	}
	return p, err
}

// FiredWakeOf reads the task's fired wake id with its results; ID 0 when
// the task has no such fired wake.
func (s *Store) FiredWakeOf(ctx context.Context, task, wake int64) (route.FiredWake, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT results FROM subtask_wakes WHERE id = $1 AND parent = $2 AND state = 'fired'`,
		wake, task).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.FiredWake{}, nil
	}
	if err != nil {
		return route.FiredWake{}, err
	}
	w := route.FiredWake{ID: wake}
	return w, json.Unmarshal(raw, &w.Results)
}
