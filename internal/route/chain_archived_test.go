package route_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// archivedLedger is runningLedger with the given tasks archived.
func archivedLedger(ids ...int64) replay.Ledger {
	led := runningLedger()
	led.Archived = ids
	return led
}

// TestParallelChainTreatsAnArchivedSubtaskAsFinished: an archived
// subtask, open in Vikunja (of a project Gordon does not route), is
// finished: never started, and the sibling it blocks starts; an archived
// blocker outside the graph blocks nothing either.
func TestParallelChainTreatsAnArchivedSubtaskAsFinished(t *testing.T) {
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

// TestSequentialChainSkipsAnArchivedSubtask: the first subtask archived,
// the chain starts the next one in its place.
func TestSequentialChainSkipsAnArchivedSubtask(t *testing.T) {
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

// TestChainOfArchivedSubtasksCompletes: every subtask archived, the chain
// is complete, as when every one is done.
func TestChainOfArchivedSubtasksCompletes(t *testing.T) {
	st := graphParent(node(41, 1, nil), node(42, 2, []int64{41}))
	_, fd := decideChain(t, parallelRouter(), st, archivedLedger(41, 42))
	expectFamily(t, fd, run.VikunjaChain, route.Act, route.ReasonChainComplete)
	if len(fd.Starts) != 0 {
		t.Errorf("started %v, want nothing", startIDs(fd))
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
