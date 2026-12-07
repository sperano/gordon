package graph

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// inFlightStatuses are the statuses of a subtask the chain started.
var inFlightStatuses = []store.TaskStatus{store.StatusQueued, store.StatusRunning, store.StatusReview,
	store.StatusWaitingOnYou}

// schedule is the scheduler's view of parent's subtasks from the ledger:
// each finished (closed), in flight (started), on a cycle of blocked-by
// edges, blocked by a sibling not finished, or ready; and its project's
// slot use. A blocker outside the subtasks is not read: such a subtask
// shows ready.
func (r *Resolver) schedule(ctx context.Context, project string, subs []store.TaskView,
	edges []store.BlockedByEdge) (*ChainSchedule, error) {
	use, err := r.Store.RunSlotUse(ctx, project)
	if err != nil {
		return nil, err
	}
	s := &ChainSchedule{Parallel: slices.Contains(r.ParallelProjects, project), Nodes: []ScheduleNode{},
		Slots: &SlotUse{Slots: use.Slots, Used: use.Used}}
	finished := map[int64]bool{}
	for _, t := range subs {
		finished[t.ID] = t.Row.Status == store.StatusDone || t.Row.Status == store.StatusWontDo
	}
	open := map[int64][]int64{}
	for _, e := range edges {
		if !finished[e.Task] && !finished[e.BlockedBy] {
			open[e.Task] = append(open[e.Task], e.BlockedBy)
		}
	}
	cycle := route.OnCycle(open)
	for _, t := range subs {
		n := ScheduleNode{Task: ID(t.ID), State: nodeState(t, finished[t.ID], cycle[t.ID], len(open[t.ID]) > 0),
			WaitingOn: []ID{}}
		waits := slices.Sorted(slices.Values(open[t.ID]))
		for _, b := range waits {
			n.WaitingOn = append(n.WaitingOn, ID(b))
		}
		s.Nodes = append(s.Nodes, n)
	}
	return s, nil
}

func nodeState(t store.TaskView, finished, cycle, blocked bool) ScheduleState {
	switch {
	case finished:
		return ScheduleStateFinished
	case slices.Contains(inFlightStatuses, t.Row.Status):
		return ScheduleStateInFlight
	case cycle:
		return ScheduleStateCycle
	case blocked:
		return ScheduleStateBlocked
	}
	return ScheduleStateReady
}
