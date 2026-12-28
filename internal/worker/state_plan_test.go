package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakePlans serves a plan and records each read's task and revision.
type fakePlans struct {
	plan  route.PlanState
	err   error
	reads [][2]int64
}

func (f *fakePlans) PlanStateOf(_ context.Context, task int64, revision int) (route.PlanState, error) {
	f.reads = append(f.reads, [2]int64{task, int64(revision)})
	return f.plan, f.err
}

// keepPlanEvent is a keep-plan command of revision 2 on task 5.
func keepPlanEvent() event.Event {
	return event.Event{Kind: event.CommandTask, OnTask: &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Name: event.CommandKeepPlan, Task: 5, Revision: 2}}
}

// TestStateReaderReadsThePlanOfAPlanCommand: a plan command reads its
// task's plan and the revision it names; another command reads none.
func TestStateReaderReadsThePlanOfAPlanCommand(t *testing.T) {
	cfg := profiletest.Defaults()
	plans := &fakePlans{plan: route.PlanState{Latest: 2, Revision: &route.PlanRevision{Revision: 2, Title: "T"}}}
	st, err := StateReader{Config: cfg, Tasks: gordonTaskFive(), Plans: plans}.Read(context.Background(),
		keepPlanEvent(), replay.Ledger{})
	if err != nil || st.Plan == nil || !reflect.DeepEqual(*st.Plan, plans.plan) {
		t.Fatalf("plan %+v, %v; want %+v", st.Plan, err, plans.plan)
	}
	if !reflect.DeepEqual(plans.reads, [][2]int64{{5, 2}}) {
		t.Errorf("reads %v, want task 5 revision 2", plans.reads)
	}
	cancel := keepPlanEvent()
	cancel.Command.Name, cancel.Command.Revision = event.CommandCancel, 0
	plans.reads = nil
	if st, _ = (StateReader{Config: cfg, Tasks: gordonTaskFive(), Plans: plans}).Read(context.Background(), cancel,
		replay.Ledger{}); st.Plan != nil || len(plans.reads) != 0 {
		t.Errorf("a cancel read %v: %+v", plans.reads, st.Plan)
	}
}

// TestStateReaderPlanFailures: a failed read, or no reader, fails the
// read (the decision is retried) and leaves the plan unread.
func TestStateReaderPlanFailures(t *testing.T) {
	cfg := profiletest.Defaults()
	down := errors.New("plans down")
	st, err := StateReader{Config: cfg, Tasks: gordonTaskFive(), Plans: &fakePlans{err: down}}.Read(
		context.Background(), keepPlanEvent(), replay.Ledger{})
	if !errors.Is(err, down) || st.Plan != nil {
		t.Errorf("failed read: %+v, %v", st.Plan, err)
	}
	st, err = StateReader{Config: cfg, Tasks: gordonTaskFive()}.Read(context.Background(), keepPlanEvent(), replay.Ledger{})
	if !errors.Is(err, errNoPlans) || st.Plan != nil {
		t.Errorf("no reader: %+v, %v", st.Plan, err)
	}
}

// fakePlanning serves a planning and counts its reads.
type fakePlanning struct {
	planning route.PlanningState
	err      error
	reads    []int64
}

func (f *fakePlanning) PlanningStateOf(_ context.Context, task int64) (route.PlanningState, error) {
	f.reads = append(f.reads, task)
	return f.planning, f.err
}

// commandEvent is command name on task 5.
func commandEvent(name event.CommandName) event.Event {
	return event.Event{Kind: event.CommandTask, OnTask: &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Name: name, Task: 5}}
}

// TestStateReaderReadsThePlanning: a planning command and a start read
// the task's planning; an ask reads none.
func TestStateReaderReadsThePlanning(t *testing.T) {
	want := route.PlanningState{Request: "web-r1", State: route.PlanningActive}
	for name, reads := range map[event.CommandName]bool{event.CommandPlanNow: true, event.CommandCancelPlanning: true,
		event.CommandStart: true, event.CommandAsk: false} {
		planning := &fakePlanning{planning: want}
		st, err := StateReader{Config: profiletest.Defaults(), Tasks: gordonTaskFive(), Planning: planning}.Read(
			context.Background(), commandEvent(name), replay.Ledger{})
		switch {
		case err != nil:
			t.Errorf("%s: %v", name, err)
		case reads && (st.Planning == nil || *st.Planning != want || !reflect.DeepEqual(planning.reads, []int64{5})):
			t.Errorf("%s: planning %+v, reads %v; want %+v of task 5", name, st.Planning, planning.reads, want)
		case !reads && (st.Planning != nil || len(planning.reads) != 0):
			t.Errorf("%s: planning %+v, reads %v; want none", name, st.Planning, planning.reads)
		}
	}
}

// TestStateReaderPlanningFailures: a failed read fails the read and
// leaves the planning unread; without a reader, a planning command's
// read fails, a start's does not (it decides without a planning).
func TestStateReaderPlanningFailures(t *testing.T) {
	cfg := profiletest.Defaults()
	down := errors.New("planning down")
	st, err := StateReader{Config: cfg, Tasks: gordonTaskFive(), Planning: &fakePlanning{err: down}}.Read(
		context.Background(), commandEvent(event.CommandStart), replay.Ledger{})
	if !errors.Is(err, down) || st.Planning != nil {
		t.Errorf("failed read: %+v, %v", st.Planning, err)
	}
	st, err = StateReader{Config: cfg, Tasks: gordonTaskFive()}.Read(context.Background(),
		commandEvent(event.CommandPlanNow), replay.Ledger{})
	if !errors.Is(err, errNoPlanning) || st.Planning != nil {
		t.Errorf("no reader, plan-now: %+v, %v", st.Planning, err)
	}
	st, err = StateReader{Config: cfg, Tasks: gordonTaskFive()}.Read(context.Background(),
		commandEvent(event.CommandStart), replay.Ledger{})
	if err != nil || st.Planning != nil {
		t.Errorf("no reader, start: %+v, %v", st.Planning, err)
	}
}
