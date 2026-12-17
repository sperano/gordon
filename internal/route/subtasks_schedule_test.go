package route_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// agentParent is parent 40 (no chain label) with its agent subtasks.
func agentParent(items ...route.AgentSubtask) route.State {
	parent := &event.Task{ID: 40, ProjectID: sillage, Assignees: []string{"claude-opus"}, Buckets: []string{"To-Do"}}
	return route.State{Task: parent, AgentSubtasks: &route.AgentSubtasks{Items: items}}
}

// agentSub is proposal id, created as task 100+id, in state and row
// status, blocked by the given proposals.
func agentSub(id int64, state, status string, ran bool, blockedBy ...int64) route.AgentSubtask {
	return route.AgentSubtask{ID: id, State: state, Subtask: 100 + id, Status: status, Ran: ran, BlockedBy: blockedBy}
}

func decideAgentSubtasks(t *testing.T, r route.Router, st route.State) (route.FamilyDecision, bool) {
	t.Helper()
	d := r.DecideAuthenticated(updated(t, task(40, sillage, nil)), st, replay.Ledger{})
	return familyOf(d, run.VikunjaSubtasks)
}

// TestAgentSubtaskSchedule: approved subtasks start once the siblings
// they wait for released them, never a proposal; every one at once in a
// parallel project, one at a time otherwise.
func TestAgentSubtaskSchedule(t *testing.T) {
	a, p := route.ProposalApproved, route.ProposalProposed
	items := []route.AgentSubtask{
		agentSub(1, a, route.StatusBacklog, false),
		agentSub(2, a, route.StatusBacklog, false),
		agentSub(3, a, route.StatusBacklog, false, 1),
		agentSub(4, p, route.StatusBacklog, false),
		agentSub(5, a, route.StatusDone, true),
	}
	for _, c := range []struct {
		name   string
		r      route.Router
		items  []route.AgentSubtask
		starts []int64
		nodes  map[int64]route.NodeState
	}{
		{"parallel", parallelRouter(), items, []int64{101, 102}, map[int64]route.NodeState{101: route.NodeStarting,
			102: route.NodeStarting, 103: route.NodeBlocked, 104: route.NodeProposed, 105: route.NodeFinished}},
		{"sequential", router(), items, []int64{101}, map[int64]route.NodeState{101: route.NodeStarting,
			102: route.NodeWaitingTurn, 103: route.NodeBlocked, 104: route.NodeProposed, 105: route.NodeFinished}},
		{"sequential under way", router(), append([]route.AgentSubtask{agentSub(6, a, route.StatusRunning, true)},
			items[1:2]...), nil, map[int64]route.NodeState{106: route.NodeInFlight, 102: route.NodeWaitingTurn}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fd, ok := decideAgentSubtasks(t, c.r, agentParent(c.items...))
			if !ok {
				t.Fatal("no agent subtask family")
			}
			var got []int64
			for _, s := range fd.Starts {
				if s.Chain != 40 || s.Agent != "claude-opus" {
					t.Errorf("start %+v, want a step of parent 40 with its agent", s)
				}
				got = append(got, s.TaskID)
			}
			if !slices.Equal(got, c.starts) || !maps.Equal(states(fd.Schedule), c.nodes) {
				t.Errorf("starts %v nodes %v, want %v %v", got, states(fd.Schedule), c.starts, c.nodes)
			}
		})
	}
}

// TestAgentSubtaskScheduleDoneParent: a done parent's approved subtasks
// still start: the owner's go may come after the parent closed.
func TestAgentSubtaskScheduleDoneParent(t *testing.T) {
	st := agentParent(agentSub(1, route.ProposalApproved, route.StatusBacklog, false),
		agentSub(2, route.ProposalProposed, route.StatusBacklog, false))
	st.Task.Done = true
	fd, ok := decideAgentSubtasks(t, router(), st)
	if !ok {
		t.Fatal("no agent subtask family")
	}
	want := []route.Start{{TaskID: 101, Agent: "claude-opus", Chain: 40}}
	if fd.Outcome != route.Act || !slices.Equal(fd.Starts, want) {
		t.Errorf("outcome %s starts %+v, want act %+v", fd.Outcome, fd.Starts, want)
	}
}

// TestAgentSubtaskScheduleNone: no family for a parent with nothing to
// schedule, nor for a chain parent (its chain schedules them).
func TestAgentSubtaskScheduleNone(t *testing.T) {
	waiting := agentParent(agentSub(1, route.ProposalProposed, route.StatusBacklog, false))
	if _, ok := decideAgentSubtasks(t, router(), waiting); ok {
		t.Error("a family for proposals only")
	}
	chain := agentParent(agentSub(1, route.ProposalApproved, route.StatusBacklog, false))
	chain.Task.Labels = []string{"chain"}
	d := router().DecideAuthenticated(updated(t, task(40, sillage, []string{"chain"})), chain, runningLedger())
	if _, ok := familyOf(d, run.VikunjaSubtasks); ok {
		t.Error("a family for a chain parent")
	}
}

// TestChainSparesProposals: a chain never starts an agent's proposal
// waiting for the owner's go (a sequential one waits at it, holding the
// chain for the owner) and counts a rejected one as finished.
func TestChainSparesProposals(t *testing.T) {
	st := graphParent(node(41, 1, nil), node(42, 2, nil), node(43, 3, nil))
	st.AgentSubtasks = &route.AgentSubtasks{Items: []route.AgentSubtask{
		{ID: 1, State: route.ProposalProposed, Subtask: 41}, {ID: 2, State: route.ProposalRejected, Subtask: 42}}}
	_, fd := decideChain(t, router(), st, runningLedger())
	if len(fd.Starts) != 0 || fd.Reason != route.ReasonChainStuck {
		t.Errorf("sequential starts %v reason %q, want none, held", startIDs(fd), fd.Reason)
	}
	_, fd = decideChain(t, parallelRouter(), st, runningLedger())
	want := map[int64]route.NodeState{41: route.NodeProposed, 42: route.NodeFinished, 43: route.NodeStarting}
	if !slices.Equal(startIDs(fd), []int64{43}) || !maps.Equal(states(fd.Schedule), want) {
		t.Errorf("parallel starts %v nodes %v", startIDs(fd), states(fd.Schedule))
	}
}

// parentLedger is a ledger with parent 40's row in status and its runs.
func parentLedger(status string, runs ...route.RunRecord) replay.Ledger {
	return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: status}}, Runs: runs}
}

// decideParentStatus decides parent 40's update and returns its status
// change and its agent subtask family.
func decideParentStatus(t *testing.T, st route.State, led replay.Ledger) (*route.StatusChange, route.FamilyDecision, bool) {
	t.Helper()
	d := router().DecideAuthenticated(updated(t, task(40, sillage, nil)), st, led)
	fd, ok := familyOf(d, run.VikunjaSubtasks)
	return d.StatusChange, fd, ok
}

// TestAgentSubtaskStartMakesTheParentRunning: the start of an approved
// subtask makes an idle parent running; a parent closed, running or in
// review keeps its status (the change is limited to the idle ones).
func TestAgentSubtaskStartMakesTheParentRunning(t *testing.T) {
	st := agentParent(agentSub(1, route.ProposalApproved, route.StatusBacklog, false))
	c, fd, ok := decideParentStatus(t, st, parentLedger(route.StatusWaitingOnYou))
	if !ok || len(fd.Starts) != 1 {
		t.Fatalf("family %+v (%v), want one start", fd, ok)
	}
	want := []string{route.StatusBacklog, route.StatusQueued, route.StatusWaitingOnYou}
	if c == nil || c.TaskID != 40 || c.Status != route.StatusRunning || !slices.Equal(c.From, want) {
		t.Fatalf("status change %+v, want 40 running from %v", c, want)
	}
	st.Task.Done = true
	if c, _, _ := decideParentStatus(t, st, parentLedger(route.StatusDone)); c == nil || c.Status != route.StatusDone {
		t.Errorf("done parent's status change %+v, want it kept done", c)
	}
}

// TestAgentSubtasksSettledParentWaitsOnTheOwner: a running parent whose
// agent subtasks all settled (or wait for the owner's go) waits on the
// owner; one with a subtask still to settle, a pending wake, a run of
// its own or a post-merge step under way, or not running changes
// nothing.
func TestAgentSubtasksSettledParentWaitsOnTheOwner(t *testing.T) {
	a, p := route.ProposalApproved, route.ProposalProposed
	done := agentSub(1, a, route.StatusDone, true)
	proposed := agentSub(2, p, route.StatusBacklog, false)
	active := route.RunRecord{Name: "own", Active: true, Exists: true, Family: run.TaskImplement, TaskID: 40}
	step := route.RunRecord{Name: "step", Active: true, Exists: true, Family: run.PostMergeSteps, TaskID: 40}
	for _, c := range []struct {
		name    string
		items   []route.AgentSubtask
		wake    bool
		led     replay.Ledger
		settled bool
	}{
		{"settled", []route.AgentSubtask{done, proposed}, false, parentLedger(route.StatusRunning), true},
		{"one running", []route.AgentSubtask{done, agentSub(3, a, route.StatusRunning, true)}, false,
			parentLedger(route.StatusRunning), false},
		{"one not created", []route.AgentSubtask{done, {ID: 4, State: a}}, false,
			parentLedger(route.StatusRunning), false},
		{"wake pending", []route.AgentSubtask{done}, true, parentLedger(route.StatusRunning), false},
		{"own run", []route.AgentSubtask{done}, false, parentLedger(route.StatusRunning, active), false},
		{"step run", []route.AgentSubtask{done}, false, parentLedger(route.StatusRunning, step), false},
		{"not running", []route.AgentSubtask{done}, false, parentLedger(route.StatusWaitingOnYou), false},
		{"no subtasks", nil, false, parentLedger(route.StatusRunning), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := agentParent(c.items...)
			if c.wake {
				st.AgentSubtasks.Wake = &route.PendingWake{ID: 7, Members: []int64{1}}
			}
			change, fd, ok := decideParentStatus(t, st, c.led)
			if !c.settled {
				if ok || change != nil {
					t.Errorf("family %+v (%v), change %+v, want neither", fd, ok, change)
				}
				return
			}
			if !ok || fd.Outcome != route.Ignore || fd.Reason != route.ReasonSubtasksSettled {
				t.Fatalf("family %+v (%v), want ignored as %s", fd, ok, route.ReasonSubtasksSettled)
			}
			want := []string{route.StatusRunning}
			if change == nil || change.TaskID != 40 || change.Status != route.StatusWaitingOnYou ||
				!slices.Equal(change.From, want) {
				t.Errorf("status change %+v, want 40 waiting on you from running", change)
			}
		})
	}
}
