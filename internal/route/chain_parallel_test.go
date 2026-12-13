package route_test

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// sillage is the test configuration's project the chain tests use.
const sillage = 136

// parallelRouter is the test router with project sillage's chains
// parallel.
func parallelRouter() route.Router {
	r := router()
	for i, p := range r.Config.Projects {
		if p.VikunjaID == sillage {
			r.Config.Projects[i].ParallelSubtasks = true
		}
	}
	return r
}

// graphParent is chain parent 40, running, with the given subtasks.
func graphParent(subs ...event.Task) route.State {
	parent := &event.Task{ID: 40, ProjectID: sillage, Labels: []string{"chain"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"To-Do"}}
	for _, s := range subs {
		parent.Relations.Subtasks = append(parent.Relations.Subtasks, event.Related{ID: s.ID, ProjectID: sillage})
	}
	return route.State{Task: parent, Subtasks: subs}
}

// node is subtask id at index idx, blocked by the given tasks (open
// unless done lists them).
func node(id, idx int64, blockedBy []int64, done ...int64) event.Task {
	t := event.Task{ID: id, ProjectID: sillage, Index: idx, Buckets: []string{"To-Do"}}
	for _, b := range blockedBy {
		t.Relations.BlockedBy = append(t.Relations.BlockedBy, event.Related{ID: b, ProjectID: sillage, Done: slices.Contains(done, b)})
	}
	return t
}

// running is a ledger with parent 40 running and the given rows.
func runningLedger(rows ...replay.TaskStatus) replay.Ledger {
	return replay.Ledger{Tasks: append([]replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}}, rows...)}
}

// decideChain decides parent 40's update and returns its chain family.
func decideChain(t *testing.T, r route.Router, st route.State, led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := r.DecideAuthenticated(updated(t, task(40, sillage, []string{"chain"})), st, led)
	fd, ok := familyOf(d, run.VikunjaChain)
	if !ok {
		t.Fatalf("no chain family in %+v", d)
	}
	return d, fd
}

func startIDs(fd route.FamilyDecision) []int64 {
	out := []int64{}
	for _, s := range fd.Starts {
		if s.Chain != 40 || s.Agent != "claude-opus" {
			panic("start not of parent 40's chain with its agent")
		}
		out = append(out, s.TaskID)
	}
	return out
}

func states(s *route.Schedule) map[int64]route.NodeState {
	out := map[int64]route.NodeState{}
	for _, n := range s.Nodes {
		out[n.TaskID] = n.State
	}
	return out
}

// TestParallelChainStartsEveryFreeSubtask pins the startable rule: every
// open subtask not in flight whose blockers are all done starts, in index
// order then id; one blocked by an open sibling or an open task outside
// the graph waits on it; a done blocker outside the graph blocks nothing.
func TestParallelChainStartsEveryFreeSubtask(t *testing.T) {
	st := graphParent(node(41, 2, nil), node(42, 1, nil), node(43, 3, []int64{42}),
		node(44, 4, []int64{900}, 900), node(45, 4, []int64{901}))
	d, fd := decideChain(t, parallelRouter(), st, runningLedger())
	expectFamily(t, fd, run.VikunjaChain, route.Act, "")
	if got, want := startIDs(fd), []int64{42, 41, 44}; !slices.Equal(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	want := map[int64]route.NodeState{41: route.NodeStarting, 42: route.NodeStarting, 43: route.NodeBlocked,
		44: route.NodeStarting, 45: route.NodeBlocked}
	if got := states(fd.Schedule); !reflect.DeepEqual(got, want) {
		t.Errorf("nodes %v, want %v", got, want)
	}
	if n := fd.Schedule.Nodes[4]; n.TaskID != 45 || !slices.Equal(n.WaitingOn, []int64{901}) {
		t.Errorf("node %+v, want 45 waiting on the outside task 901", n)
	}
	if s := fd.Schedule; s.Parent != 40 || s.ProjectID != sillage || s.Project != "sillage" || !s.Parallel {
		t.Errorf("schedule %+v", s)
	}
	if d.StatusChange == nil || d.StatusChange.Status != route.StatusRunning {
		t.Errorf("status %+v, want running", d.StatusChange)
	}
}

// TestSequentialChainStartsOneAtATime pins the default: the same graph
// starts only its first startable subtask, the others wait their turn.
func TestSequentialChainStartsOneAtATime(t *testing.T) {
	st := graphParent(node(41, 2, nil), node(42, 1, nil), node(43, 3, []int64{42}))
	_, fd := decideChain(t, router(), st, runningLedger())
	if got := startIDs(fd); !slices.Equal(got, []int64{42}) {
		t.Errorf("started %v, want [42]", got)
	}
	want := map[int64]route.NodeState{41: route.NodeWaitingTurn, 42: route.NodeStarting, 43: route.NodeBlocked}
	if got := states(fd.Schedule); !reflect.DeepEqual(got, want) || fd.Schedule.Parallel {
		t.Errorf("nodes %v (parallel %v), want %v", got, fd.Schedule.Parallel, want)
	}
}

// TestParallelChainNeverRestartsAStartedSubtask pins at most one start
// per subtask: one in flight (by its row or its open pull request) and
// one the owner stopped (the chain's started notice, its row idle) are
// not started again, the stopped one gets its notice, and the subtask it
// blocks waits on it while the others go on.
func TestParallelChainNeverRestartsAStartedSubtask(t *testing.T) {
	stopped := notice.HTML(notice.Chain{Web: "https://vikunja.spe.quebec", StartBucket: "Doing"}.
		ParallelStartedText(event.Task{ID: 42, Index: 2}, "claude-opus", false))
	prOpen := node(44, 4, nil)
	prOpen.Labels = []string{"pr open"}
	st := graphParent(node(41, 1, nil), node(42, 2, nil), node(43, 3, []int64{42}), prOpen, node(45, 5, nil))
	st.Comments = []event.TaskComment{{ID: 1, Author: "gordon", Body: stopped}}
	led := runningLedger(replay.TaskStatus{TaskID: 41, Status: route.StatusRunning},
		replay.TaskStatus{TaskID: 42, Status: route.StatusBacklog})
	_, fd := decideChain(t, parallelRouter(), st, led)
	if got := startIDs(fd); !slices.Equal(got, []int64{45}) {
		t.Errorf("started %v, want only the free 45", got)
	}
	if got := keys(fd.Actions); !slices.Equal(got, []string{"post-notice:vikunja/task/40:chain-stopped:42"}) {
		t.Errorf("actions %v, want the stopped notice of 42", got)
	}
	want := map[int64]route.NodeState{41: route.NodeInFlight, 42: route.NodeHeld, 43: route.NodeBlocked,
		44: route.NodeInFlight, 45: route.NodeStarting}
	if got := states(fd.Schedule); !reflect.DeepEqual(got, want) {
		t.Errorf("nodes %v, want %v", got, want)
	}
}

// TestParallelChainStatus pins the parent's status once nothing starts:
// running while a subtask is in flight, waiting on the owner when only a
// held subtask (stopped, or no-agent) keeps it; while its subtasks wait
// only for open blockers it stays as it is (a chain just started goes
// queued, as a sequential one does).
func TestParallelChainStatus(t *testing.T) {
	noAgent := node(42, 2, nil)
	noAgent.Labels = []string{"no-agent"}
	cases := []struct {
		name   string
		st     route.State
		led    replay.Ledger
		reason string
		status string
	}{
		{"in flight", graphParent(node(41, 1, nil), node(43, 3, []int64{41})),
			runningLedger(replay.TaskStatus{TaskID: 41, Status: route.StatusReview}), route.ReasonChainWaiting, ""},
		{"no-agent held", graphParent(noAgent, node(43, 3, []int64{42})), runningLedger(), "", route.StatusWaitingOnYou},
		{"outside blockers", graphParent(node(41, 1, []int64{900})), runningLedger(), route.ReasonBlocked, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideChain(t, parallelRouter(), c.st, c.led)
			if fd.Reason != c.reason && !(c.reason == "" && fd.Reason == route.ReasonChainStuck) {
				t.Errorf("reason %q, want %q", fd.Reason, c.reason)
			}
			got := ""
			if d.StatusChange != nil {
				got = d.StatusChange.Status
			}
			if got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
		})
	}
}

// TestChainCycleIsReported pins that a blocked-by cycle is never a silent
// wait, in either mode: its members are cycle nodes, one notice per
// cycle names them, and with nothing else to do the parent waits on the
// owner; a free subtask still starts beside it. A cycle a member in
// flight will break is no deadlock and is not reported.
func TestChainCycleIsReported(t *testing.T) {
	cyc := []event.Task{node(41, 1, []int64{42}), node(42, 2, []int64{41})}
	for _, r := range map[string]route.Router{"sequential": router(), "parallel": parallelRouter()} {
		d, fd := decideChain(t, r, graphParent(cyc...), runningLedger())
		if got := keys(fd.Actions); !slices.Equal(got, []string{"post-notice:vikunja/task/40:chain-cycle:41-42"}) {
			t.Errorf("actions %v, want the cycle notice", got)
		}
		if fd.Reason != route.ReasonChainStuck || d.StatusChange == nil || d.StatusChange.Status != route.StatusWaitingOnYou {
			t.Errorf("reason %q status %+v, want stuck, waiting on you", fd.Reason, d.StatusChange)
		}
		if got := states(fd.Schedule); got[41] != route.NodeCycle || got[42] != route.NodeCycle {
			t.Errorf("nodes %v, want both on the cycle", got)
		}
		_, fd = decideChain(t, r, graphParent(append(slices.Clone(cyc), node(43, 3, nil))...), runningLedger())
		if got := startIDs(fd); !slices.Equal(got, []int64{43}) || len(fd.Actions) != 1 {
			t.Errorf("with a free subtask: started %v, actions %v", got, keys(fd.Actions))
		}
		_, fd = decideChain(t, r, graphParent(cyc...), runningLedger(replay.TaskStatus{TaskID: 41, Status: route.StatusRunning}))
		if len(fd.Actions) != 0 || fd.Reason != route.ReasonChainWaiting {
			t.Errorf("cycle with a member in flight: actions %v reason %q, want none, waiting", keys(fd.Actions), fd.Reason)
		}
	}
	// A two-task cycle through a task outside the graph: 41 blocks and is
	// blocked by 900.
	out := node(41, 1, []int64{900})
	out.Relations.Blocking = []event.Related{{ID: 900}}
	_, fd := decideChain(t, parallelRouter(), graphParent(out), runningLedger())
	if got := keys(fd.Actions); !slices.Equal(got, []string{"post-notice:vikunja/task/40:chain-cycle:41"}) {
		t.Errorf("outside cycle: actions %v", got)
	}
}

// TestScheduleIsDeterministic pins the order: the same state, its
// subtasks read in any order, starts the same subtasks and records the
// same schedule.
func TestScheduleIsDeterministic(t *testing.T) {
	subs := []event.Task{node(41, 3, nil), node(42, 1, nil), node(43, 1, nil), node(44, 2, []int64{42}), node(45, 5, nil)}
	_, first := decideChain(t, parallelRouter(), graphParent(subs...), runningLedger())
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20 {
		shuffled := slices.Clone(subs)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		_, fd := decideChain(t, parallelRouter(), graphParent(shuffled...), runningLedger())
		if !reflect.DeepEqual(fd.Starts, first.Starts) || !reflect.DeepEqual(fd.Schedule, first.Schedule) {
			t.Fatalf("decided %+v %+v, want %+v %+v", fd.Starts, fd.Schedule, first.Starts, first.Schedule)
		}
	}
	if got := startIDs(first); !slices.Equal(got, []int64{42, 43, 41, 45}) {
		t.Errorf("order %v, want index then id", got)
	}
}

// TestFinishedChildUnblocksAndWakesItsParent pins the hand-off: a child's
// done update requeues its parent (and the tasks it blocked), and the
// parent's decision starts the sibling that waited on it, not the child.
func TestFinishedChildUnblocksAndWakesItsParent(t *testing.T) {
	child := &event.Task{ID: 42, ProjectID: sillage, Done: true, Relations: event.Relations{
		Parents: []event.Related{{ID: 40, ProjectID: sillage}}, Blocking: []event.Related{{ID: 43, ProjectID: sillage}}}}
	d := parallelRouter().DecideAuthenticated(updated(t, task(42, sillage, nil)), route.State{Task: child}, replay.Ledger{})
	if got := requeued(d); !slices.Equal(got, []int64{40, 43}) {
		t.Fatalf("requeued %v, want the parent and the blocked sibling", got)
	}
	done := node(42, 2, nil)
	done.Done = true
	st := graphParent(node(41, 1, nil), done, node(43, 3, []int64{42}, 42))
	_, fd := decideChain(t, parallelRouter(), st, runningLedger(replay.TaskStatus{TaskID: 41, Status: route.StatusRunning}))
	if got := startIDs(fd); !slices.Equal(got, []int64{43}) {
		t.Errorf("started %v, want the unblocked 43", got)
	}
	if got := states(fd.Schedule); got[42] != route.NodeFinished {
		t.Errorf("nodes %v, want 42 finished", got)
	}
}
