package route

import (
	"slices"

	"github.com/sperano/gordon/internal/run"
)

// Admission is the commit's last word on a decision's starts and runs.
// The store reads the ledger in the transaction that records the
// decision, under its project's scheduler lock, and these pure
// functions apply what it read: a subtask whose start is pending or
// whose run is not finished is not started again (another decision
// did: it is in flight), a parallel chain starts no more subtasks than
// its project has free slots, the rest waiting for one
// (NodeWaitingSlot) in the schedule's order, a sequential agent's
// schedule starts none while another of its subtasks is under way, and
// an agent's subtask the owner has not approved is never started.

// Unbounded is a free slot count without a limit.
const Unbounded = -1

// SlotLedger is what the store read of a family's starts under its
// project's scheduler lock (AdmissionReads says what to read).
type SlotLedger struct {
	// Busy are those of the read subtasks with a start pending or a run
	// not finished.
	Busy map[int64]bool
	// Free is how many of the project's slots are free, Unbounded
	// without a limit; read for a parallel schedule only.
	Free int
}

// Admits reports a family whose starts the scheduler admits: a chain's
// or an agent's subtasks', with a schedule and a start.
func Admits(fd FamilyDecision) bool {
	return fd.Schedule != nil && scheduled(fd.Family) && len(fd.Starts) > 0
}

// scheduled reports a family whose starts the scheduler admits: a
// chain's, and an agent's subtasks'.
func scheduled(f run.Family) bool { return f == run.TaskChain || f == run.TaskSubtasks }

// AdmissionReads is what the store reads to admit fd's starts: the
// subtasks whose busy state counts (every node of a sequential agent's
// schedule, the starts otherwise) and whether the project's slot use
// counts (a parallel schedule).
func AdmissionReads(fd FamilyDecision) (busyOf []int64, slots bool) {
	if sequentialSubtasks(fd) {
		return nodeIDs(fd.Schedule), false
	}
	return fd.StartIDs(), fd.Schedule.Parallel
}

// sequentialSubtasks reports an agent's schedule that starts one
// subtask at a time.
func sequentialSubtasks(fd FamilyDecision) bool {
	return !fd.Schedule.Parallel && fd.Family == run.TaskSubtasks
}

// Admit applies the ledger to an admitted family's starts (Admits): a
// sequential agent's schedule with a subtask under way starts none, each
// start waiting its turn; otherwise a busy subtask is in flight and not
// started, and past the free slots of a parallel schedule the others
// wait for one.
func Admit(fd *FamilyDecision, l SlotLedger) {
	if sequentialSubtasks(*fd) && len(l.Busy) > 0 {
		waitTurn(fd)
		return
	}
	free := Unbounded
	if fd.Schedule.Parallel {
		free = l.Free
	}
	var kept []Start
	for _, s := range fd.Starts {
		switch {
		case l.Busy[s.TaskID]:
			setNode(fd.Schedule, s.TaskID, NodeInFlight)
		case free != Unbounded && len(kept) >= free:
			setNode(fd.Schedule, s.TaskID, NodeWaitingSlot)
		default:
			kept = append(kept, s)
		}
	}
	keepStarts(fd, kept)
}

// waitTurn holds every start of a sequential schedule whose other
// subtask is under way.
func waitTurn(fd *FamilyDecision) {
	for _, s := range fd.Starts {
		setNode(fd.Schedule, s.TaskID, NodeWaitingTurn)
	}
	keepStarts(fd, nil)
}

// keepStarts leaves fd with the starts kept, waiting for the chain when
// none is and the family gave no reason.
func keepStarts(fd *FamilyDecision, kept []Start) {
	fd.Starts = kept
	if len(kept) == 0 && fd.Reason == "" {
		fd.Reason = ReasonChainWaiting
	}
}

// RefuseProposalStarts drops fd's starts of agents' subtasks the owner
// has not approved (refused, each to its proposal's state): a proposed
// one's node waits for the go, a rejected one's is finished (its close
// as won't do pending), as the chain's plan marks them.
func RefuseProposalStarts(fd *FamilyDecision, refused map[int64]string) {
	if len(refused) == 0 {
		return
	}
	var kept []Start
	for _, s := range fd.Starts {
		state, ok := refused[s.TaskID]
		switch {
		case !ok:
			kept = append(kept, s)
		case state == ProposalRejected:
			setNode(fd.Schedule, s.TaskID, NodeFinished)
		default:
			setNode(fd.Schedule, s.TaskID, NodeProposed)
		}
	}
	keepStarts(fd, kept)
}

// RefuseUnapprovedRuns turns each start family (run.AgentFamilies)
// whose run is of an agent's subtask the owner has not approved
// (refused, each to its proposal's state) into the refusal
// ReasonProposalNotApproved, with no run and no write, and drops the
// decision's change of that task to running.
func RefuseUnapprovedRuns(dec *Decision, refused map[int64]string) {
	if len(refused) == 0 {
		return
	}
	for i := range dec.Families {
		fd := &dec.Families[i]
		if slices.ContainsFunc(fd.Runs, func(rn Run) bool { return isStartRun(rn) && refused[rn.Identity.TaskID] != "" }) {
			fd.Outcome, fd.Reason, fd.Runs, fd.Actions = Ignore, ReasonProposalNotApproved, nil, nil
		}
	}
	if c := dec.StatusChange; c != nil && c.Status == StatusRunning && refused[c.TaskID] != "" {
		dec.StatusChange = nil
	}
}

// isStartRun reports a run that starts a task's work: an implementation
// run (run.AgentFamilies), whichever family dispatches it (a start
// command's task-command family, or a queued start its blockers
// released).
func isStartRun(rn Run) bool { return slices.Contains(run.AgentFamilies, rn.Identity.Family) }

// StartRunTasks are the tasks of the decision's start runs, each once.
func StartRunTasks(dec Decision) []int64 {
	var out []int64
	for _, fd := range dec.Families {
		for _, rn := range fd.Runs {
			if id := rn.Identity.TaskID; isStartRun(rn) && id > 0 && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// KeepParentIdle drops the decision's change of a parent to running
// that the start of its agent subtasks made (subtasksStatus) when the
// scheduler admitted none and none is in flight: every start waits for
// a slot or was refused, so nothing of the parent runs yet. A run the
// decision dispatches (Dispatch) keeps its own change.
func KeepParentIdle(dec *Decision) {
	c := dec.StatusChange
	if c == nil || c.Status != StatusRunning {
		return
	}
	if slices.ContainsFunc(dec.Families, func(fd FamilyDecision) bool { return fd.Outcome == Dispatch }) {
		return
	}
	for _, fd := range dec.Families {
		if fd.Family != run.TaskSubtasks || fd.Schedule == nil || fd.Schedule.Parent != c.TaskID {
			continue
		}
		inFlight := slices.ContainsFunc(fd.Schedule.Nodes, func(n ScheduleNode) bool {
			return n.State == NodeInFlight
		})
		if len(fd.Starts) == 0 && !inFlight {
			dec.StatusChange = nil
		}
	}
}

// HandledElsewhere is dec once another delivery handled its request:
// every family a duplicate, nothing to run, write or start.
func HandledElsewhere(dec Decision) Decision {
	families := make([]FamilyDecision, len(dec.Families))
	for i, fd := range dec.Families {
		fd.Outcome, fd.Reason, fd.Runs, fd.Actions, fd.Starts = Duplicate, ReasonRequestHandled, nil, nil, nil
		families[i] = fd
	}
	dec.Families, dec.Outcome, dec.Reason = families, Duplicate, ReasonRequestHandled
	dec.StatusChange, dec.Subtasks = nil, nil
	return dec
}

// StartIDs are the tasks fd starts, in its order.
func (fd FamilyDecision) StartIDs() []int64 {
	out := make([]int64, len(fd.Starts))
	for i, s := range fd.Starts {
		out[i] = s.TaskID
	}
	return out
}

// nodeIDs are the schedule's subtasks.
func nodeIDs(s *Schedule) []int64 {
	out := make([]int64, len(s.Nodes))
	for i, n := range s.Nodes {
		out[i] = n.TaskID
	}
	return out
}

func setNode(s *Schedule, id int64, state NodeState) {
	for i := range s.Nodes {
		if s.Nodes[i].TaskID == id {
			s.Nodes[i].State = state
		}
	}
}
