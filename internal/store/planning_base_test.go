package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// expectBaseRevision checks the transcript task's planning base
// revision, as PlanOf (the task page) and PlanningOf (the board) read it.
func expectBaseRevision(t *testing.T, s *store.Store, want int) {
	t.Helper()
	plan, err := s.PlanOf(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Planning == nil || plan.Planning.BaseRevision != want {
		t.Errorf("PlanOf planning %+v, want base revision %d", plan.Planning, want)
	}
	rows, err := s.PlanningOf(ctx, []int64{transcriptTask})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].BaseRevision != want {
		t.Errorf("PlanningOf = %+v, want one row with base revision %d", rows, want)
	}
}

// TestPlanningBaseRevisionIsTheLatestWhenRequested: a first request has
// base 0 and keeps it once its own revision 1 is proposed; a request made
// after revision 1 (a request for changes) has base 1.
func TestPlanningBaseRevisionIsTheLatestWhenRequested(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	requestPlan(t, owner, "r1")
	expectBaseRevision(t, ws, 0)
	if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Italian"), planAuthor, "r1"); err != nil {
		t.Fatalf("ProposePlan under the request: %v", err)
	}
	expectBaseRevision(t, ws, 0)
	planReply(t, ws, "r1", true)
	requestPlan(t, owner, "r2")
	expectBaseRevision(t, ws, 1)
}
