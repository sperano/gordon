package graph

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// inFlightStatuses are the statuses of a subtask the chain started.
var inFlightStatuses = []store.TaskStatus{store.StatusQueued, store.StatusRunning, store.StatusReview,
	store.StatusReadyToMerge, store.StatusWaitingOnYou}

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
	proj, _ := r.Routing.ProjectNamed(project)
	s := &ChainSchedule{Parallel: proj.ParallelSubtasks, Nodes: []ScheduleNode{},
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
	overlaps, err := r.overlaps(ctx, subs)
	if err != nil {
		return nil, err
	}
	for _, t := range subs {
		n := ScheduleNode{Task: ID(t.ID), State: nodeState(t, finished[t.ID], cycle[t.ID], len(open[t.ID]) > 0),
			WaitingOn: []ID{}, OverlapsWith: overlaps[t.ID]}
		waits := slices.Sorted(slices.Values(open[t.ID]))
		for _, b := range waits {
			n.WaitingOn = append(n.WaitingOn, ID(b))
		}
		s.Nodes = append(s.Nodes, n)
	}
	return s, nil
}

// overlaps are, by subtask, the other subtasks whose open pull requests
// share a changed file with its own, ordered by id; each subtask has a
// list, empty for none.
func (r *Resolver) overlaps(ctx context.Context, subs []store.TaskView) (map[int64][]ID, error) {
	out := make(map[int64][]ID, len(subs))
	vik := make([]int64, len(subs))
	for i, t := range subs {
		out[t.ID], vik[i] = []ID{}, t.Row.VikunjaID
	}
	if len(subs) < 2 {
		return out, nil
	}
	files, err := r.Store.OpenPullRequestFiles(ctx, vik)
	if err != nil {
		return nil, err
	}
	for _, a := range subs { // subs are ordered by id
		for _, b := range subs {
			fa, fb := files[a.Row.VikunjaID], files[b.Row.VikunjaID]
			if a.ID != b.ID && slices.ContainsFunc(fa, func(f string) bool { return slices.Contains(fb, f) }) {
				out[a.ID] = append(out[a.ID], ID(b.ID))
			}
		}
	}
	return out, nil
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
