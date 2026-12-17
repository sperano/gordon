package store

import (
	"context"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// schedulerLock serializes the scheduling decisions of one project: the
// starts a decision admits are checked against the pending starts and
// the runs the decisions before it recorded. Its class keeps it apart
// from every other advisory lock (the two-key form never overlaps the
// one-key form).
const schedulerLock = `SELECT pg_advisory_xact_lock(hashtext('gordon/scheduler'), hashtext($1))`

// pendingStarts are the inbox rows of Gordon's own start commands not
// decided yet, with the task each starts and the chain parent it steps
// (0 for none).
const pendingStarts = `SELECT (convert_from(body, 'UTF8')::jsonb->>'task')::bigint AS task,
		coalesce((convert_from(body, 'UTF8')::jsonb->>'chain')::bigint, 0) AS chain
	FROM inbox WHERE state = 'pending' AND source = '` + string(event.SourceCommand) + `'
		AND headers->>'` + SyntheticHeader + `' = '` + SyntheticStart + `'`

// runsUsed counts a project's runs not finished (an agent submitted or
// about to be).
const runsUsed = `SELECT count(*) FROM runs WHERE project = $1 AND state <> '` + runFinished + `'`

// slotsUsed counts a project's slots in use: its runs not finished and
// the start commands its chains queued and the worker has not decided
// yet.
const slotsUsed = `SELECT (` + runsUsed + `)
	+ (SELECT count(*) FROM (` + pendingStarts + `) s JOIN tasks p ON p.task_key = s.chain WHERE p.project = $1)`

// projectSlots reads a project's concurrency slots, 0 (unbounded)
// without settings.
const projectSlots = `SELECT coalesce((SELECT concurrency_slots FROM project_settings WHERE project = $1), 0)`

// RunSlotUse is the web role's read of SlotUse: the project's slots and
// its runs not finished, without the start commands not decided yet
// (the web role reads no inbox body), which the worker counts too.
func (s *Store) RunSlotUse(ctx context.Context, project string) (SlotUse, error) {
	var u SlotUse
	err := s.pool.QueryRow(ctx, `SELECT (`+projectSlots+`), (`+runsUsed+`)`, project).Scan(&u.Slots, &u.Used)
	return u, err
}

// SlotUse is a project's concurrency slots (0: unbounded) and how many
// are in use.
type SlotUse struct {
	Slots int
	Used  int
}

// Free is how many slots are free; unbounded without a limit.
func (u SlotUse) Free() int {
	if u.Slots == 0 {
		return unbounded
	}
	return max(u.Slots-u.Used, 0)
}

// SlotUse reads a project's slots (project_settings.concurrency_slots;
// unbounded without settings) and how many are in use.
func (s *Store) SlotUse(ctx context.Context, project string) (SlotUse, error) {
	return slotUse(ctx, s.pool, project)
}

func slotUse(ctx context.Context, q querier, project string) (SlotUse, error) {
	var u SlotUse
	err := q.QueryRow(ctx, `SELECT (`+projectSlots+`), (`+slotsUsed+`)`, project).Scan(&u.Slots, &u.Used)
	return u, err
}

// WaitingParents are the parents of a project that may wait for a slot,
// at most limit, by task key: a chain parent under way (running or
// queued) with a subtask not started yet (backlog), or an open parent
// with an approved agent subtask in the backlog. Requeuing one that
// waits for nothing decides nothing new.
func (s *Store) WaitingParents(ctx context.Context, project string, limit int) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT task_key FROM (SELECT p.task_key FROM tasks p
		JOIN task_relations r ON r.other_id = p.id AND r.kind = 'parent'
		JOIN tasks c ON c.id = r.task_id
		WHERE p.project = $1 AND p.status IN ('running', 'queued') AND c.status = 'backlog'
		UNION SELECT a.parent FROM agent_subtasks a
		JOIN tasks p ON p.task_key = a.parent JOIN tasks c ON c.task_key = a.subtask
		WHERE p.project = $1 AND p.status NOT IN ('done', 'wont_do') AND a.state = 'approved'
			AND c.status = 'backlog') w
		ORDER BY task_key LIMIT $2`, project, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// admitStarts checks each chain family's starts against the ledger, in
// the transaction that records them, under its project's scheduler lock:
// a subtask whose start is pending or whose run is not finished is not
// started again (another decision did: it is in flight), and a parallel
// chain starts no more subtasks than its project has free slots, the
// rest waiting for one (route.NodeWaitingSlot) in the schedule's order.
// A start command is decided after the lock is released, so the pending
// starts count until then. An agent's subtask the owner has not approved
// is never started (refuseProposalStarts).
func admitStarts(ctx context.Context, tx pgx.Tx, dec *route.Decision) error {
	for i := range dec.Families {
		fd := &dec.Families[i]
		if fd.Schedule == nil || !scheduled(fd.Family) || len(fd.Starts) == 0 {
			continue
		}
		if err := refuseProposalStarts(ctx, tx, fd); err != nil {
			return err
		}
		if len(fd.Starts) == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, schedulerLock, fd.Schedule.Project); err != nil {
			return err
		}
		busy, err := busyTasks(ctx, tx, startIDs(fd))
		if err != nil {
			return err
		}
		if !fd.Schedule.Parallel && fd.Family == run.VikunjaSubtasks {
			// One agent subtask at a time: none starts while another is
			// starting or running.
			if busy, err = busyTasks(ctx, tx, nodeIDs(fd.Schedule)); err != nil {
				return err
			}
			if len(busy) > 0 {
				waitTurn(fd)
				continue
			}
		}
		free := unbounded
		if fd.Schedule.Parallel {
			u, err := slotUse(ctx, tx, fd.Schedule.Project)
			if err != nil {
				return err
			}
			free = u.Free()
		}
		admit(fd, busy, free)
	}
	keepParentIdle(dec)
	return nil
}

// keepParentIdle drops the decision's change of a parent to running
// that the start of its agent subtasks made (route's subtasksStatus)
// when the scheduler admitted none and none is in flight: every start
// waits for a slot or was refused, so nothing of the parent runs yet. A run the
// decision dispatches (Dispatch) keeps its own change.
func keepParentIdle(dec *route.Decision) {
	c := dec.StatusChange
	if c == nil || c.Status != route.StatusRunning {
		return
	}
	if slices.ContainsFunc(dec.Families, func(fd route.FamilyDecision) bool { return fd.Outcome == route.Dispatch }) {
		return
	}
	for _, fd := range dec.Families {
		if fd.Family != run.VikunjaSubtasks || fd.Schedule == nil || fd.Schedule.Parent != c.TaskID {
			continue
		}
		inFlight := slices.ContainsFunc(fd.Schedule.Nodes, func(n route.ScheduleNode) bool {
			return n.State == route.NodeInFlight
		})
		if len(fd.Starts) == 0 && !inFlight {
			dec.StatusChange = nil
		}
	}
}

// scheduled reports a family whose starts the scheduler admits: a
// chain's, and an agent's subtasks'.
func scheduled(f run.Family) bool { return f == run.VikunjaChain || f == run.VikunjaSubtasks }

// nodeIDs are the schedule's subtasks.
func nodeIDs(s *route.Schedule) []int64 {
	out := make([]int64, len(s.Nodes))
	for i, n := range s.Nodes {
		out[i] = n.TaskID
	}
	return out
}

// waitTurn holds every start of a sequential schedule whose other
// subtask is under way.
func waitTurn(fd *route.FamilyDecision) {
	for _, s := range fd.Starts {
		setNode(fd.Schedule, s.TaskID, route.NodeWaitingTurn)
	}
	fd.Starts = nil
	if fd.Reason == "" {
		fd.Reason = route.ReasonChainWaiting
	}
}

// unbounded is a free slot count without a limit.
const unbounded = -1

func startIDs(fd *route.FamilyDecision) []int64 {
	out := make([]int64, len(fd.Starts))
	for i, s := range fd.Starts {
		out[i] = s.TaskID
	}
	return out
}

// busyTasks are those of ids with a start pending or a run not finished.
func busyTasks(ctx context.Context, tx pgx.Tx, ids []int64) (map[int64]bool, error) {
	rows, err := tx.Query(ctx, `SELECT s.task FROM (`+pendingStarts+`) s WHERE s.task = ANY($1)
		UNION SELECT (identity->>'task_id')::bigint FROM runs
		WHERE identity->>'task_id' = ANY($2) AND state <> '`+runFinished+`'`, ids, idTexts(ids))
	if err != nil {
		return nil, err
	}
	busy, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	out := make(map[int64]bool, len(busy))
	for _, id := range busy {
		out[id] = true
	}
	return out, err
}

// idTexts are ids as the text runs_task indexes.
func idTexts(ids []int64) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.FormatInt(id, 10)
	}
	return out
}

// admit applies the ledger to a family's starts: a busy subtask is in
// flight and not started, and past free (unbounded: no limit) the others
// wait for a slot.
func admit(fd *route.FamilyDecision, busy map[int64]bool, free int) {
	var kept []route.Start
	for _, s := range fd.Starts {
		switch {
		case busy[s.TaskID]:
			setNode(fd.Schedule, s.TaskID, route.NodeInFlight)
		case free != unbounded && len(kept) >= free:
			setNode(fd.Schedule, s.TaskID, route.NodeWaitingSlot)
		default:
			kept = append(kept, s)
		}
	}
	fd.Starts = kept
	if len(kept) == 0 && fd.Reason == "" {
		fd.Reason = route.ReasonChainWaiting
	}
}

func setNode(s *route.Schedule, id int64, state route.NodeState) {
	for i := range s.Nodes {
		if s.Nodes[i].TaskID == id {
			s.Nodes[i].State = state
		}
	}
}
