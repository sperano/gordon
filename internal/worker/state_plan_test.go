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
