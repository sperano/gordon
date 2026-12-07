package route

import (
	"cmp"
	"slices"

	"github.com/sperano/gordon/internal/event"
)

// NodeState is a subtask's state in its parent's schedule: what the
// scheduler (the chain family) saw of it when it last decided the parent.
type NodeState string

// The node states. The store turns a starting node it cannot admit for
// want of a project slot into NodeWaitingSlot.
const (
	// NodeFinished is a subtask marked done: it unblocks its edges.
	NodeFinished NodeState = "finished"
	// NodeInFlight is a subtask started (its row queued, running, in
	// review or waiting on the owner) or with its pull request open.
	NodeInFlight NodeState = "in_flight"
	// NodeHeld is a subtask the scheduler does not start: one the owner
	// stopped after the scheduler started it, or one carrying no-agent
	// when its turn came.
	NodeHeld NodeState = "held"
	// NodeCycle is a subtask on a blocked-by cycle: it can never start
	// until the owner breaks the cycle, which a notice asks for.
	NodeCycle NodeState = "cycle"
	// NodeBlocked waits for the open tasks blocking it (WaitingOn).
	NodeBlocked NodeState = "blocked"
	// NodeWaitingTurn is a startable subtask of a sequential schedule
	// waiting for the subtask before it (one at a time).
	NodeWaitingTurn NodeState = "waiting_turn"
	// NodeStarting is a subtask whose start the decision queues.
	NodeStarting NodeState = "starting"
	// NodeWaitingSlot is a startable subtask of a parallel schedule that
	// no free project slot admitted: it starts when one frees.
	NodeWaitingSlot NodeState = "waiting_slot"
)

// ScheduleNode is one subtask of a schedule.
type ScheduleNode struct {
	TaskID int64     `json:"task_id"`
	State  NodeState `json:"state"`
	// WaitingOn are the open tasks blocking a blocked or cycle node, in
	// any project: siblings and tasks outside the graph alike.
	WaitingOn []int64 `json:"waiting_on,omitempty"`
}

// Schedule is a chain parent's subtask graph as its decision saw it,
// which the store records (task_schedules) and whose starting nodes it
// admits under the parent project's slot lock. Nodes are in schedule
// order: the subtasks' Vikunja index, then id.
type Schedule struct {
	Parent int64 `json:"parent"`
	// ProjectID and Project are the parent's Vikunja project id (a
	// requeue names it) and its routing project, whose slots a parallel
	// schedule's starts take.
	ProjectID int64  `json:"project_id"`
	Project   string `json:"project"`
	// Parallel is a parallel schedule (profile.Project.ParallelSubtasks):
	// every startable node starts, as the project's free slots allow.
	// Otherwise one subtask at a time, as the chain always ran.
	Parallel bool           `json:"parallel"`
	Nodes    []ScheduleNode `json:"nodes"`
}

// Starting are the nodes the decision starts, in schedule order.
func (s Schedule) Starting() []int64 {
	var out []int64
	for _, n := range s.Nodes {
		if n.State == NodeStarting {
			out = append(out, n.TaskID)
		}
	}
	return out
}

// scheduleOrder is the order a schedule starts its nodes in: Vikunja's
// index (the chain order), then the id. Deterministic, so two decisions
// of one parent from the same state pick the same nodes.
func scheduleOrder(a, b event.Task) int {
	return cmp.Or(cmp.Compare(a.Index, b.Index), cmp.Compare(a.ID, b.ID))
}

// cycles returns the open subtasks on a blocked-by cycle, as the sorted
// members of each strongly connected component of more than one task (or
// a task blocking itself): among the open subtasks, by their open
// blocked-by edges, and with any open task t is both blocked by and
// blocking (a two-task cycle through a task outside the graph). A longer
// cycle through tasks outside the graph is not seen: its nodes wait on
// their outside blockers, which the schedule reports.
func cycles(pending []event.Task) [][]int64 {
	edges := make(map[int64][]int64, len(pending))
	for _, t := range pending {
		for _, b := range t.OpenBlockers() {
			edges[t.ID] = append(edges[t.ID], b.ID)
		}
	}
	var out [][]int64
	seen := map[int64]bool{}
	for _, t := range pending {
		if seen[t.ID] {
			continue
		}
		comp := component(t.ID, edges)
		if len(comp) == 1 && !outsideCycle(t) && !slices.Contains(edges[t.ID], t.ID) {
			continue
		}
		for _, id := range comp {
			seen[id] = true
		}
		out = append(out, comp)
	}
	return out
}

// outsideCycle reports an open task t is both blocked by and blocking.
func outsideCycle(t event.Task) bool {
	return slices.ContainsFunc(t.OpenBlockers(), func(b event.Related) bool {
		return slices.ContainsFunc(t.Relations.Blocking, func(o event.Related) bool { return o.ID == b.ID })
	})
}

// component is the sorted strongly connected component of id: the tasks
// id reaches by edges and that reach id back.
func component(id int64, edges map[int64][]int64) []int64 {
	from := reach(id, edges)
	var out []int64
	for other := range from {
		if reach(other, edges)[id] {
			out = append(out, other)
		}
	}
	if !slices.Contains(out, id) {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// OnCycle are the tasks of a blocked-by graph (each task to the tasks
// blocking it) that are on a cycle: those that reach themselves.
func OnCycle(edges map[int64][]int64) map[int64]bool {
	out := map[int64]bool{}
	for id := range edges {
		if reach(id, edges)[id] {
			out[id] = true
		}
	}
	return out
}

// reach is every task id reaches by one edge or more.
func reach(id int64, edges map[int64][]int64) map[int64]bool {
	seen := map[int64]bool{}
	stack := slices.Clone(edges[id])
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, edges[n]...)
	}
	return seen
}

// openIDs are the ids of the open tasks blocking t.
func openIDs(t event.Task) []int64 {
	var out []int64
	for _, b := range t.OpenBlockers() {
		out = append(out, b.ID)
	}
	return out
}
