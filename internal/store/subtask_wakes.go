package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// SyntheticWake is Gordon's own wake command (the header's value).
const SyntheticWake = "wake"

// WakeKey is the idempotency key of wake's command: one per wake.
func WakeKey(wake int64) string { return event.WakeCommand(0, wake).Key }

// A wake fires once, whatever path tries it, by this argument: every
// write that can settle a member (a task row's status, a run recorded
// with its status, a proposal decided or linked) is made before the
// transaction locks the parent's pending wake (fireWake: FOR UPDATE)
// and reads the members; the lock is held to commit. Of two transactions
// that each settle a member, the second to lock the wake reads after the
// first committed, so it sees both: the last member to settle always
// fires the wake, and the state check (pending) makes every later try a
// no-op. A wake recorded after its last member settled fires at record
// time: the record locks the members' rows (FOR SHARE) before it reads
// them, so a concurrent settling write either commits first (the record
// sees it) or waits for the record to commit (and then finds the wake
// pending).
//
// Lock order: task rows, then the wake. A task-row write (applyStatus,
// a run's status) locks its rows and then tries
// the wakes of their parents; a decision with subtask writes
// (recordSubtasks) locks the parent's row before it locks the parent's
// wake (recordWake, decideProposals), so its later changeStatus of that
// row takes no new lock. Without that first lock, a decision recording
// a wake on P (wake, then P's row) and a status write of P and its subtask S
// (P's row, then P's wake) deadlock. The paths that lock a wake and no
// task row (LinkProposal, a dead-lettered create-task, the backstop)
// take nothing after it. The reconciler's backstop (FirePendingWakes)
// tries the pending wakes again, a bounded number per pass, least
// recently tried first.

// recordWake records the decision's wake request: over the batch's
// proposals, the subtasks it names, or every proposal of the parent no
// fired wake reported. A request recorded already (its key) is not
// recorded again; one joins the parent's pending wake. ok is false when
// nothing is left to wait for.
func recordWake(ctx context.Context, tx pgx.Tx, w *route.SubtaskWrites) (bool, error) {
	var asked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM subtask_wakes WHERE parent = $1 AND $2 = ANY(requests))`,
		w.Parent, w.WakeKey).Scan(&asked); err != nil || asked {
		return err == nil, err
	}
	members, err := wakeMembers(ctx, tx, w)
	if err != nil || len(members) == 0 {
		return false, err
	}
	if err := lockMembers(ctx, tx, w.Parent); err != nil {
		return false, err
	}
	pending, current, err := pendingWake(ctx, tx, w.Parent)
	if err != nil {
		return false, err
	}
	if pending == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO subtask_wakes (parent, state, members, requests)
			VALUES ($1, 'pending', $2, ARRAY[$3]) RETURNING id`, w.Parent, members, w.WakeKey).Scan(&pending)
	} else {
		_, err = tx.Exec(ctx, `UPDATE subtask_wakes SET members = $2, requests = array_append(requests, $3),
			updated_at = now() WHERE id = $1`, pending, union(current, members), w.WakeKey)
	}
	if err != nil {
		return false, err
	}
	_, err = fireWake(ctx, tx, pending)
	return err == nil, err
}

// wakeMembers are the proposal ids a wake request waits for.
func wakeMembers(ctx context.Context, tx pgx.Tx, w *route.SubtaskWrites) ([]int64, error) {
	var rows pgx.Rows
	var err error
	switch {
	case w.WakeBatch:
		rows, err = tx.Query(ctx, `SELECT id FROM agent_subtasks WHERE parent = $1 AND batch = $2 ORDER BY id`,
			w.Parent, w.Batch)
	case len(w.WaitFor) > 0:
		rows, err = tx.Query(ctx, `SELECT id FROM agent_subtasks WHERE parent = $1 AND subtask = ANY($2)
			AND NOT standalone ORDER BY id`, w.Parent, w.WaitFor)
	default:
		rows, err = tx.Query(ctx, `SELECT a.id FROM agent_subtasks a WHERE a.parent = $1 AND NOT a.standalone AND NOT EXISTS
			(SELECT 1 FROM subtask_wakes f WHERE f.parent = $1 AND f.state = 'fired' AND a.id = ANY(f.members))
			ORDER BY a.id`, w.Parent)
	}
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// pendingWake locks the parent's pending wake and reads its members (0
// for none).
func pendingWake(ctx context.Context, tx pgx.Tx, parent int64) (int64, []int64, error) {
	var id int64
	var members []int64
	err := tx.QueryRow(ctx, `SELECT id, members FROM subtask_wakes WHERE parent = $1 AND state = 'pending' FOR UPDATE`,
		parent).Scan(&id, &members)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	return id, members, err
}

// lockMembers locks the parent's proposals and the task rows of its
// created subtasks (FOR SHARE, in id order), before its wake: a write
// settling one waits for this transaction or is seen by it.
func lockMembers(ctx context.Context, tx pgx.Tx, parent int64) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM agent_subtasks WHERE parent = $1 ORDER BY id FOR SHARE`,
		parent); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE id IN
		(SELECT subtask FROM agent_subtasks WHERE parent = $1 AND subtask IS NOT NULL) ORDER BY id FOR SHARE`, parent)
	return err
}

// union is a's ids then b's not in a.
func union(a, b []int64) []int64 {
	out := slices.Clone(a)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// fireWake fires the wake when it is pending and every member is
// settled: its results recorded, its state fired, and Gordon's own wake
// command queued, in this transaction. It reports whether it fired.
func fireWake(ctx context.Context, tx pgx.Tx, wake int64) (bool, error) {
	var parent int64
	var members []int64
	err := tx.QueryRow(ctx, `SELECT parent, members FROM subtask_wakes WHERE id = $1 AND state = 'pending' FOR UPDATE`,
		wake).Scan(&parent, &members)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	stored, err := agentSubtasks(ctx, tx, parent)
	if err != nil {
		return false, err
	}
	items, _ := splitProposals(stored)
	results, ok := wakeResults(items, members)
	if !ok {
		return false, nil
	}
	raw, err := json.Marshal(results)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE subtask_wakes SET state = 'fired', results = $2, fired_at = now(),
		updated_at = now() WHERE id = $1`, wake, raw); err != nil {
		return false, err
	}
	d, err := syntheticCommand(event.WakeCommand(parent, wake), SyntheticWake)
	if err != nil {
		return false, err
	}
	_, err = enqueue(ctx, tx, []Delivery{d})
	return err == nil, err
}

// wakeResults are the members' results, in member order, once every
// member is settled (ok).
func wakeResults(items []route.AgentSubtask, members []int64) ([]route.WakeResult, bool) {
	settled := route.SettleSubtasks(items)
	out := make([]route.WakeResult, 0, len(members))
	for _, id := range members {
		i := slices.IndexFunc(items, func(a route.AgentSubtask) bool { return a.ID == id })
		if i < 0 || settled[id] == "" {
			return nil, false
		}
		a := items[i]
		out = append(out, route.WakeResult{Proposal: a.ID, Title: a.Title, Mode: a.Mode, Outcome: settled[id],
			TaskID: a.TaskID, Subtask: a.Subtask, Status: a.Status, Reason: a.Failure})
	}
	return out, true
}

// fireParentWake tries the parent's pending wake.
func fireParentWake(ctx context.Context, tx pgx.Tx, parent int64) (bool, error) {
	var wake int64
	err := tx.QueryRow(ctx, `SELECT id FROM subtask_wakes WHERE parent = $1 AND state = 'pending'`, parent).Scan(&wake)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fireWake(ctx, tx, wake)
}

// fireWakesOf tries the pending wakes of the parents of these
// tasks (agent subtasks whose status or runs just changed), in id order.
func fireWakesOf(ctx context.Context, tx pgx.Tx, tasks []int64) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT w.id FROM subtask_wakes w
		JOIN agent_subtasks a ON a.parent = w.parent
		WHERE w.state = 'pending' AND a.subtask = ANY($1) ORDER BY w.id`, tasks)
	if err != nil {
		return err
	}
	wakes, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, w := range wakes {
		if _, err := fireWake(ctx, tx, w); err != nil {
			return err
		}
	}
	return nil
}

// FirePendingWakes tries the pending wakes, at most limit, the least
// recently tried first, each in its own transaction that records the
// try (tried_at): the backstop of the writes that try them (a write path
// this misses, or one that failed after its own commit). Past limit
// pending wakes, successive passes cycle through them all: wakes that
// stay pending cannot starve the others. It returns how many fired.
func (s *Store) FirePendingWakes(ctx context.Context, limit int) (int, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM subtask_wakes WHERE state = 'pending'
		ORDER BY tried_at NULLS FIRST, id LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	wakes, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	fired := 0
	for _, w := range wakes {
		ok, err := s.tryWake(ctx, w)
		if err != nil {
			return fired, err
		}
		if ok {
			fired++
		}
	}
	return fired, nil
}

// tryWake is the backstop's try of one wake: fired, or still pending
// and marked tried.
func (s *Store) tryWake(ctx context.Context, wake int64) (bool, error) {
	var fired bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if fired, err = fireWake(ctx, tx, wake); err != nil || fired {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE subtask_wakes SET tried_at = now() WHERE id = $1 AND state = 'pending'`, wake)
		return err
	})
	return fired && err == nil, err
}

// storedProposal is one proposal of a parent as stored: a subtask, or
// a standalone task an ask filed.
type storedProposal struct {
	route.AgentSubtask
	standalone bool
}

// splitProposals are a parent's stored proposals split into its
// subtasks and its standalone tasks, each in creation order.
func splitProposals(stored []storedProposal) (subtasks, tasks []route.AgentSubtask) {
	for _, p := range stored {
		if p.standalone {
			tasks = append(tasks, p.AgentSubtask)
		} else {
			subtasks = append(subtasks, p.AgentSubtask)
		}
	}
	return subtasks, tasks
}

// agentSubtasks reads a parent's proposals, in creation order, with
// their rows' statuses, whether a run of theirs was recorded, and their
// cores and memory choices: the row's once it exists, else the agent's,
// and the row's agent.
func agentSubtasks(ctx context.Context, q querier, parent int64) ([]storedProposal, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.key, a.position, a.title, a.mode, a.state,
			coalesce(a.subtask, 0), coalesce(t.id, 0), coalesce(t.status, ''), a.blocked_by,
			EXISTS (SELECT 1 FROM runs r WHERE a.subtask IS NOT NULL AND r.identity->>'task_id' = a.subtask::text
				AND r.family = ANY($2)),
			EXISTS (SELECT 1 FROM subtask_wakes f WHERE f.parent = a.parent AND f.state = 'fired' AND a.id = ANY(f.members)),
			a.failure, a.standalone,
			coalesce(CASE WHEN t.id IS NULL THEN a.cores ELSE t.cores END, ''),
			coalesce(CASE WHEN t.id IS NULL THEN a.memory ELSE t.memory END, ''),
			coalesce(t.agent, '')
		FROM agent_subtasks a LEFT JOIN tasks t ON t.id = a.subtask
		WHERE a.parent = $1 ORDER BY a.id`, parent, taskFamilyNames())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (storedProposal, error) {
		var p storedProposal
		a := &p.AgentSubtask
		err := r.Scan(&a.ID, &a.Key, &a.Position, &a.Title, &a.Mode, &a.State, &a.Subtask, &a.TaskID, &a.Status,
			&a.BlockedBy, &a.Ran, &a.Reported, &a.Failure, &p.standalone, &a.Cores, &a.Memory, &a.Agent)
		return p, err
	})
}

// taskFamilyNames are run.TaskFamilies' names.
func taskFamilyNames() []string { return taskFamilies() }

// runTasks are the tasks of the runs a decision recorded.
func runTasks(dec route.Decision) []int64 {
	var out []int64
	for _, fd := range dec.Families {
		for _, rn := range fd.Runs {
			if id := rn.Identity.TaskID; id > 0 && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}
