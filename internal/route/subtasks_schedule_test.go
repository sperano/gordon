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
