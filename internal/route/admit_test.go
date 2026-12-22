package route_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	admitParent  = 40
	admitProject = "sillage"
	// customReason is a reason the family gave, which admission keeps.
	customReason = "own-reason"
)

// admitFamily is a family of parent admitParent whose schedule has a
// node per id in nodes, the ones in starts starting.
func admitFamily(f run.Family, parallel bool, nodes []int64, starts ...int64) route.FamilyDecision {
	s := &route.Schedule{Parent: admitParent, Project: admitProject, Parallel: parallel}
	fd := route.FamilyDecision{Family: f, Schedule: s}
	for _, id := range nodes {
		state := route.NodeBlocked
		if slices.Contains(starts, id) {
			state = route.NodeStarting
			fd.Starts = append(fd.Starts, route.Start{TaskID: id, Chain: admitParent})
		}
		s.Nodes = append(s.Nodes, route.ScheduleNode{TaskID: id, State: state})
	}
	return fd
}

func admitStates(s *route.Schedule) map[int64]route.NodeState {
	out := map[int64]route.NodeState{}
	for _, n := range s.Nodes {
		out[n.TaskID] = n.State
	}
	return out
}

func TestAdmits(t *testing.T) {
	ok := admitFamily(run.TaskChain, false, []int64{41}, 41)
	noSchedule := ok
	noSchedule.Schedule = nil
	for _, c := range []struct {
		name string
		fd   route.FamilyDecision
		want bool
	}{
		{"chain", ok, true},
		{"agent's subtasks", admitFamily(run.TaskSubtasks, false, []int64{41}, 41), true},
		{"no schedule", noSchedule, false},
		{"no start", admitFamily(run.TaskChain, false, []int64{41}), false},
		{"other family", admitFamily(run.TaskImplement, false, []int64{41}, 41), false},
	} {
		if got := route.Admits(c.fd); got != c.want {
			t.Errorf("%s: Admits = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAdmissionReads(t *testing.T) {
	nodes := []int64{41, 42, 43}
	for _, c := range []struct {
		name      string
		fd        route.FamilyDecision
		wantIDs   []int64
		wantSlots bool
	}{
		{"sequential agent's subtasks read every node", admitFamily(run.TaskSubtasks, false, nodes, 42), nodes, false},
		{"parallel agent's subtasks read starts and slots", admitFamily(run.TaskSubtasks, true, nodes, 42, 43), []int64{42, 43}, true},
		{"parallel chain reads starts and slots", admitFamily(run.TaskChain, true, nodes, 41, 43), []int64{41, 43}, true},
		{"sequential chain reads its starts only", admitFamily(run.TaskChain, false, nodes, 42), []int64{42}, false},
	} {
		ids, slots := route.AdmissionReads(c.fd)
		if !slices.Equal(ids, c.wantIDs) || slots != c.wantSlots {
			t.Errorf("%s: AdmissionReads = %v, %v; want %v, %v", c.name, ids, slots, c.wantIDs, c.wantSlots)
		}
	}
}

func TestAdmit(t *testing.T) {
	nodes := []int64{41, 42, 43}
	for _, c := range []struct {
		name       string
		fd         route.FamilyDecision
		ledger     route.SlotLedger
		wantStarts []int64
		wantStates map[int64]route.NodeState
		wantReason string
	}{
		{"parallel starts past the free slots wait for one", admitFamily(run.TaskChain, true, nodes, 41, 42, 43),
			route.SlotLedger{Free: 1}, []int64{41},
			map[int64]route.NodeState{41: route.NodeStarting, 42: route.NodeWaitingSlot, 43: route.NodeWaitingSlot}, ""},
		{"a busy start is in flight and takes no slot", admitFamily(run.TaskChain, true, nodes, 41, 42, 43),
			route.SlotLedger{Busy: map[int64]bool{41: true}, Free: 1}, []int64{42},
			map[int64]route.NodeState{41: route.NodeInFlight, 42: route.NodeStarting, 43: route.NodeWaitingSlot}, ""},
		{"unbounded slots start every start", admitFamily(run.TaskChain, true, nodes, 41, 42, 43),
			route.SlotLedger{Free: route.Unbounded}, []int64{41, 42, 43},
			map[int64]route.NodeState{41: route.NodeStarting, 42: route.NodeStarting, 43: route.NodeStarting}, ""},
		{"no free slot leaves the chain waiting", admitFamily(run.TaskChain, true, nodes, 41),
			route.SlotLedger{Free: 0}, nil,
			map[int64]route.NodeState{41: route.NodeWaitingSlot, 42: route.NodeBlocked, 43: route.NodeBlocked}, route.ReasonChainWaiting},
		{"a sequential schedule ignores the free slots", admitFamily(run.TaskChain, false, nodes, 42),
			route.SlotLedger{Free: 0}, []int64{42},
			map[int64]route.NodeState{41: route.NodeBlocked, 42: route.NodeStarting, 43: route.NodeBlocked}, ""},
		{"a sequential agent's subtask under way holds the starts", admitFamily(run.TaskSubtasks, false, nodes, 42),
			route.SlotLedger{Busy: map[int64]bool{41: true}}, nil,
			map[int64]route.NodeState{41: route.NodeBlocked, 42: route.NodeWaitingTurn, 43: route.NodeBlocked}, route.ReasonChainWaiting},
		{"a sequential agent's idle schedule starts", admitFamily(run.TaskSubtasks, false, nodes, 42),
			route.SlotLedger{Busy: map[int64]bool{}}, []int64{42},
			map[int64]route.NodeState{41: route.NodeBlocked, 42: route.NodeStarting, 43: route.NodeBlocked}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fd := c.fd
			route.Admit(&fd, c.ledger)
			if got := fd.StartIDs(); !slices.Equal(got, c.wantStarts) || fd.Reason != c.wantReason {
				t.Errorf("starts %v reason %q, want %v %q", got, fd.Reason, c.wantStarts, c.wantReason)
			}
			if got := admitStates(fd.Schedule); !maps.Equal(got, c.wantStates) {
				t.Errorf("nodes %v, want %v", got, c.wantStates)
			}
		})
	}
}

// TestAdmitKeepsTheFamilysReason pins that a family that admits nothing
// keeps the reason it gave rather than waiting for the chain.
func TestAdmitKeepsTheFamilysReason(t *testing.T) {
	fd := admitFamily(run.TaskSubtasks, false, []int64{41, 42}, 42)
	fd.Reason = customReason
	route.Admit(&fd, route.SlotLedger{Busy: map[int64]bool{41: true}})
	if len(fd.Starts) != 0 || fd.Reason != customReason {
		t.Errorf("starts %v reason %q, want none and %q", fd.StartIDs(), fd.Reason, customReason)
	}
}

func TestRefuseProposalStarts(t *testing.T) {
	nodes := []int64{41, 42, 43}
	fd := admitFamily(run.TaskSubtasks, true, nodes, 41, 42, 43)
	route.RefuseProposalStarts(&fd, map[int64]string{41: route.ProposalRejected, 42: route.ProposalProposed})
	want := map[int64]route.NodeState{41: route.NodeFinished, 42: route.NodeProposed, 43: route.NodeStarting}
	if got := fd.StartIDs(); !slices.Equal(got, []int64{43}) || fd.Reason != "" {
		t.Errorf("starts %v reason %q, want [43] and no reason", got, fd.Reason)
	}
	if got := admitStates(fd.Schedule); !maps.Equal(got, want) {
		t.Errorf("nodes %v, want %v", got, want)
	}

	all := admitFamily(run.TaskSubtasks, true, nodes, 42)
	route.RefuseProposalStarts(&all, map[int64]string{42: route.ProposalProposed})
	if len(all.Starts) != 0 || all.Reason != route.ReasonChainWaiting {
		t.Errorf("every start refused: starts %v reason %q, want none, %q", all.StartIDs(), all.Reason, route.ReasonChainWaiting)
	}

	reasoned := admitFamily(run.TaskSubtasks, true, nodes, 42)
	reasoned.Reason = customReason
	route.RefuseProposalStarts(&reasoned, map[int64]string{42: route.ProposalProposed})
	if len(reasoned.Starts) != 0 || reasoned.Reason != customReason {
		t.Errorf("every start refused with a reason: starts %v reason %q, want none, %q", reasoned.StartIDs(), reasoned.Reason, customReason)
	}

	none := admitFamily(run.TaskSubtasks, true, nodes, 42)
	before := admitFamily(run.TaskSubtasks, true, nodes, 42)
	route.RefuseProposalStarts(&none, map[int64]string{})
	if !reflect.DeepEqual(none, before) {
		t.Errorf("nothing refused changed the family: %+v, want %+v", none, before)
	}
}

func startRunOf(f run.Family, task int64) route.Run {
	return route.Run{Name: "r", Identity: run.Identity{Family: f, TaskID: task}}
}

func TestRefuseUnapprovedRuns(t *testing.T) {
	dec := route.Decision{
		Families: []route.FamilyDecision{
			{Family: run.TaskCommand, Outcome: route.Dispatch, Runs: []route.Run{startRunOf(run.TaskImplement, 42)}},
			{Family: run.TaskCommand, Outcome: route.Dispatch, Runs: []route.Run{startRunOf(run.TaskImplement, 43)}},
			{Family: run.TaskFollowUp, Outcome: route.Dispatch, Runs: []route.Run{startRunOf(run.TaskFollowUp, 42)}},
		},
		StatusChange: &route.StatusChange{TaskID: 42, Status: route.StatusRunning},
	}
	if got := route.StartRunTasks(dec); !slices.Equal(got, []int64{42, 43}) {
		t.Fatalf("StartRunTasks = %v, want [42 43]: implementation runs only", got)
	}
	route.RefuseUnapprovedRuns(&dec, map[int64]string{42: route.ProposalProposed})
	refused := dec.Families[0]
	if refused.Outcome != route.Ignore || refused.Reason != route.ReasonProposalNotApproved || refused.Runs != nil {
		t.Errorf("refused family = %+v, want an ignore %q without runs", refused, route.ReasonProposalNotApproved)
	}
	if dec.Families[1].Outcome != route.Dispatch || dec.Families[2].Outcome != route.Dispatch {
		t.Errorf("other families changed: %+v", dec.Families[1:])
	}
	if dec.StatusChange != nil {
		t.Errorf("status change %+v kept, want the refused task's running dropped", dec.StatusChange)
	}
}

// TestRefuseUnapprovedRunsStatusChange pins that only a refused task's
// change to running is dropped.
func TestRefuseUnapprovedRunsStatusChange(t *testing.T) {
	refused := map[int64]string{42: route.ProposalProposed}
	for _, c := range []struct {
		name   string
		change route.StatusChange
		keep   bool
	}{
		{"a refused task's running is dropped", route.StatusChange{TaskID: 42, Status: route.StatusRunning}, false},
		{"another task's running is kept", route.StatusChange{TaskID: 43, Status: route.StatusRunning}, true},
		{"a refused task's review is kept", route.StatusChange{TaskID: 42, Status: route.StatusReview}, true},
	} {
		change := c.change
		dec := route.Decision{StatusChange: &change}
		route.RefuseUnapprovedRuns(&dec, refused)
		if c.keep && (dec.StatusChange == nil || !reflect.DeepEqual(*dec.StatusChange, c.change)) {
			t.Errorf("%s: status change = %+v, want %+v", c.name, dec.StatusChange, c.change)
		}
		if !c.keep && dec.StatusChange != nil {
			t.Errorf("%s: status change = %+v, want none", c.name, dec.StatusChange)
		}
	}
}

func TestStartRunTasksCountsEachTaskOnce(t *testing.T) {
	dec := route.Decision{Families: []route.FamilyDecision{
		{Runs: []route.Run{startRunOf(run.TaskImplement, 42), startRunOf(run.TaskImplement, 0)}},
		{Runs: []route.Run{startRunOf(run.TaskImplement, 42)}},
	}}
	if got := route.StartRunTasks(dec); !slices.Equal(got, []int64{42}) {
		t.Errorf("StartRunTasks = %v, want [42]", got)
	}
}
