package route_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// archivedLedger is runningLedger with the given tasks archived, their
// rows closed (done), as the import archives a task done in Vikunja.
func archivedLedger(ids ...int64) replay.Ledger {
	led := runningLedger()
	led.Archived = ids
	for _, id := range ids {
		led.Tasks = append(led.Tasks, replay.TaskStatus{TaskID: id, Status: route.StatusDone})
	}
	return led
}

// openArchivedLedger is runningLedger with the given tasks archived and
// their rows open (backlog), as the import archives an open task of a
// project Gordon does not route.
func openArchivedLedger(ids ...int64) replay.Ledger {
	led := runningLedger()
	led.Archived = ids
	for _, id := range ids {
		led.Tasks = append(led.Tasks, replay.TaskStatus{TaskID: id, Status: route.StatusBacklog})
	}
	return led
}

// TestParallelChainTreatsAClosedArchivedSubtaskAsFinished: an archived
// subtask whose row is closed is finished: never started, and the
// sibling it blocks starts; a closed archived blocker outside the graph
// blocks nothing either.
func TestParallelChainTreatsAClosedArchivedSubtaskAsFinished(t *testing.T) {
	st := graphParent(node(41, 1, nil), node(42, 2, []int64{41}), node(43, 3, []int64{900}), node(44, 4, nil))
	_, fd := decideChain(t, parallelRouter(), st, archivedLedger(41, 900))
	expectFamily(t, fd, run.VikunjaChain, route.Act, "")
	if got, want := startIDs(fd), []int64{42, 43, 44}; !slices.Equal(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	want := map[int64]route.NodeState{41: route.NodeFinished, 42: route.NodeStarting, 43: route.NodeStarting,
		44: route.NodeStarting}
	if got := states(fd.Schedule); !reflect.DeepEqual(got, want) {
		t.Errorf("nodes %v, want %v", got, want)
	}
	if st.Subtasks[1].Relations.BlockedBy[0].Done {
		t.Error("the schedule changed the fresh state's blocker")
	}
}

// TestSequentialChainSkipsAClosedArchivedSubtask: the first subtask
// archived and closed, the chain starts the next one in its place.
func TestSequentialChainSkipsAClosedArchivedSubtask(t *testing.T) {
	st := graphParent(node(41, 1, nil), node(42, 2, nil))
	_, fd := decideChain(t, router(), st, archivedLedger(41))
	if got := startIDs(fd); !slices.Equal(got, []int64{42}) {
		t.Errorf("started %v, want [42]", got)
	}
	want := map[int64]route.NodeState{41: route.NodeFinished, 42: route.NodeStarting}
	if got := states(fd.Schedule); !reflect.DeepEqual(got, want) {
		t.Errorf("nodes %v, want %v", got, want)
	}
}

// TestChainOfArchivedSubtasksCompletes: every subtask archived and
// closed, the chain is complete, as when every one is done. (Until the
// import's archived open tasks were told apart, this test archived open
// subtasks and expected the chain complete: an open archived subtask now
// holds it, TestOpenArchivedSubtaskHoldsTheChain.)
func TestChainOfArchivedSubtasksCompletes(t *testing.T) {
	st := graphParent(node(41, 1, nil), node(42, 2, []int64{41}))
	_, fd := decideChain(t, parallelRouter(), st, archivedLedger(41, 42))
	expectFamily(t, fd, run.VikunjaChain, route.Act, route.ReasonChainComplete)
	if len(fd.Starts) != 0 {
		t.Errorf("started %v, want nothing", startIDs(fd))
	}
}

// TestOpenArchivedSubtaskHoldsTheChain: an archived subtask whose row is
// open is not finished: Gordon can never start it, so the chain is held
// for the owner (no completion, no MarkDone of a nested chain, no
// stopped notice), in both schedules.
func TestOpenArchivedSubtaskHoldsTheChain(t *testing.T) {
	for _, c := range []struct {
		name string
		r    route.Router
	}{{"parallel", parallelRouter()}, {"sequential", router()}} {
		t.Run(c.name, func(t *testing.T) {
			st := graphParent(node(41, 1, nil), node(42, 2, nil))
			st.Subtasks[1].Done = true
			// Nested: a complete chain would mark itself done.
			st.ParentsRead, st.Parents = true, []event.Task{{ID: 30, ProjectID: sillage, Labels: []string{"chain"}}}
			d, fd := decideChain(t, c.r, st, openArchivedLedger(41))
			expectFamily(t, fd, run.VikunjaChain, route.Act, route.ReasonChainArchived)
			if len(fd.Starts) != 0 || len(fd.Actions) != 0 {
				t.Errorf("starts %v, actions %+v; want the chain only held", startIDs(fd), fd.Actions)
			}
			want := map[int64]route.NodeState{41: route.NodeHeld, 42: route.NodeFinished}
			if got := states(fd.Schedule); !reflect.DeepEqual(got, want) {
				t.Errorf("nodes %v, want %v", got, want)
			}
			if d.StatusChange == nil || d.StatusChange.Status != route.StatusWaitingOnYou {
				t.Errorf("status change %+v, want waiting on the owner", d.StatusChange)
			}
		})
	}
}

// TestOpenArchivedBlockerBlocks: a subtask blocked by an archived task
// whose row is open is blocked (waiting on it), never started, and the
// chain waits on the owner, who alone can close or unarchive it.
func TestOpenArchivedBlockerBlocks(t *testing.T) {
	for _, c := range []struct {
		name string
		r    route.Router
	}{{"parallel", parallelRouter()}, {"sequential", router()}} {
		t.Run(c.name, func(t *testing.T) {
			st := graphParent(node(41, 1, []int64{900}))
			d, fd := decideChain(t, c.r, st, openArchivedLedger(900))
			expectFamily(t, fd, run.VikunjaChain, route.Act, route.ReasonChainArchived)
			if len(fd.Starts) != 0 {
				t.Errorf("started %v", startIDs(fd))
			}
			if n := fd.Schedule.Nodes[0]; n.State != route.NodeBlocked || !slices.Equal(n.WaitingOn, []int64{900}) {
				t.Errorf("node %+v, want blocked on 900", n)
			}
			if d.StatusChange == nil || d.StatusChange.Status != route.StatusWaitingOnYou {
				t.Errorf("status change %+v, want waiting on the owner", d.StatusChange)
			}
		})
	}
}

// TestArchivedParentsChainStartsNothing: the chain of an archived parent,
// read-only as a done one, does not step.
func TestArchivedParentsChainStartsNothing(t *testing.T) {
	st := graphParent(node(41, 1, nil))
	_, fd := decideChain(t, parallelRouter(), st, archivedLedger(40))
	expectFamily(t, fd, run.VikunjaChain, route.Ignore, route.ReasonTaskArchived)
	if len(fd.Starts) != 0 || len(fd.Actions) != 0 {
		t.Errorf("family %+v acts on an archived parent", fd)
	}
}
