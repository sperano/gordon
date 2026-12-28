package store_test

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// expectStamp checks task's PlanStamp: latest, approved and applied as
// given, and the planning row's state and updated_at (none for state "").
func expectStamp(t *testing.T, s *store.Store, dbURL string, task int64, latest, approved int, applied bool,
	state string) {
	t.Helper()
	got, err := s.PlanStampOf(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	want := store.PlanStamp{Latest: latest, Approved: approved, Applied: applied, PlanningState: state}
	if state != "" {
		var at time.Time
		storetest.QueryRow(t, dbURL, `SELECT updated_at FROM task_planning WHERE task_id = $1`, []any{task}, &at)
		want.PlanningAt = &at
	}
	if got.Latest != want.Latest || got.Approved != want.Approved || got.Applied != want.Applied ||
		got.PlanningState != want.PlanningState || (got.PlanningAt == nil) != (want.PlanningAt == nil) ||
		(got.PlanningAt != nil && !got.PlanningAt.Equal(*want.PlanningAt)) {
		t.Errorf("stamp %+v, want %+v", got, want)
	}
}

// TestPlanStampFollowsPlanning: the stamp moves with each planning step
// and each revision, a revision request included, while the task's
// status stays put.
func TestPlanStampFollowsPlanning(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	expectStamp(t, ws, dbURL, transcriptTask, 0, 0, false, "")
	requestPlan(t, owner, "r1")
	expectStamp(t, ws, dbURL, transcriptTask, 0, 0, false, route.PlanningWaiting)
	if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
		t.Fatal(err)
	}
	expectStamp(t, ws, dbURL, transcriptTask, 0, 0, false, route.PlanningActive)
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("First"), planAuthor, "r1"); err != nil {
		t.Fatal(err)
	}
	planReply(t, ws, "r1", true)
	expectStamp(t, ws, dbURL, transcriptTask, 1, 0, false, route.PlanningReady)
	requestPlan(t, owner, "r2")
	expectStamp(t, ws, dbURL, transcriptTask, 1, 0, false, route.PlanningWaiting)
	if err := ws.MarkPlanning(ctx, transcriptTask, "r2"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Second"), planAuthor, "r2"); err != nil {
		t.Fatal(err)
	}
	expectStamp(t, ws, dbURL, transcriptTask, 2, 0, false, route.PlanningActive)
}

// TestPlanStampFollowsTheApproval: the approval and then its apply each
// change the stamp of a plan never requested through planning.
func TestPlanStampFollowsTheApproval(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusBacklog, 0)
	propose(t, s, planTask, taskRevision("Add Italian"))
	expectStamp(t, s, dbURL, planTask, 1, 0, false, "")
	complete(t, s, "k1", approvalDecision("k1", 1, route.PlanResolved{Task: &route.PlanChoices{}}))
	expectStamp(t, s, dbURL, planTask, 1, 1, false, "")
	if _, err := s.ApplyPlan(ctx, planTask, 1, route.PlanApply{Title: "Add Italian"}, "eric"); err != nil {
		t.Fatal(err)
	}
	expectStamp(t, s, dbURL, planTask, 1, 1, true, "")
}

// TestPlanStampReadByTheWebRole: the web role reads the stamp; a task
// without a plan reads the zero stamp.
func TestPlanStampReadByTheWebRole(t *testing.T) {
	_, web, _ := webStore(t)
	if got, err := web.PlanStampOf(ctx, 101); err != nil || got != (store.PlanStamp{}) {
		t.Errorf("stamp %+v, %v; want the zero stamp", got, err)
	}
}
