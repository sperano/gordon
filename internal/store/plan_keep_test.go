package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// keepDecision is the keep-plan decision of revision of the transcript
// task under command key, as the router decides it on a task its
// answered request holds in waiting on the owner.
func keepDecision(key string, revision int) route.Decision {
	by := "command/task/5/" + key
	return route.Decision{Outcome: route.Act, DeliveryKey: by,
		PlanKept: &route.PlanKeep{Task: transcriptTask, Revision: revision, By: by},
		Planning: &route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonKept,
			From: route.PlanningAnswered},
		StatusChange: &route.StatusChange{TaskID: transcriptTask, Status: route.StatusBacklog,
			From: []string{route.StatusWaitingOnYou}},
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act}}}
}

// readyPlan has the transcript task's request r1 answered with revision
// 1 of its plan: plan_ready, the task waiting on the owner.
func readyPlan(t *testing.T, owner, ws *store.Store) {
	t.Helper()
	requestPlan(t, owner, "r1")
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Italian"), planAuthor, "r1"); err != nil {
		t.Fatalf("ProposePlan: %v", err)
	}
	planReply(t, ws, "r1", true)
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Fatalf("status %q, want waiting_on_you", got)
	}
}

// expectNotKept checks the transcript task's plan records no keep.
func expectNotKept(t *testing.T, s *store.Store) {
	t.Helper()
	plan, err := s.PlanOf(ctx, transcriptTask)
	if err != nil || plan.Kept != nil {
		t.Errorf("kept %+v, %v; want none", plan.Kept, err)
	}
}

// TestKeepPlanReturnsTheTaskToTheBacklog: a keep records the revision
// kept under its command's key, supersedes the answered request as kept
// and moves the task back to the backlog; the kept revision is then
// approved as any latest revision.
func TestKeepPlanReturnsTheTaskToTheBacklog(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	readyPlan(t, owner, ws)
	if got := completeAs(t, owner, ws, "k1", keepDecision("k1", 1)); got.Outcome != route.Act || got.PlanKept == nil {
		t.Fatalf("keep %+v, want act", got)
	}
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonKept)
	plan, err := ws.PlanOf(ctx, transcriptTask)
	if err != nil || plan.Kept == nil || plan.Kept.Revision != 1 || plan.Kept.By != "command/task/5/k1" ||
		plan.Kept.KeptAt.IsZero() || plan.KeptAt(1) == nil || plan.Approval != nil {
		t.Fatalf("plan kept %+v, approval %+v, %v; want revision 1 kept by k1, none approved", plan.Kept,
			plan.Approval, err)
	}
	if st, err := ws.PlanStateOf(ctx, transcriptTask, 1); err != nil || st.Kept != 1 || st.Latest != 1 {
		t.Errorf("plan state %+v, %v; want revision 1 latest and kept", st, err)
	}
	approve := route.Decision{Outcome: route.Act, DeliveryKey: "command/task/5/a1",
		Plan:     &route.PlanApproval{Task: transcriptTask, Revision: 1, By: "command/task/5/a1"},
		Planning: keptApproved(),
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act}}}
	if got := complete(t, owner, "a1", approve); got.Outcome != route.Act || got.Plan == nil {
		t.Fatalf("approval of the kept revision %+v, want act", got)
	}
	if plan, err := ws.PlanOf(ctx, transcriptTask); err != nil || plan.Approval == nil || plan.Approval.Revision != 1 {
		t.Errorf("approval %+v, %v; want revision 1", plan.Approval, err)
	}
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonApproved)
}

// keptApproved is the planning change of an approval of the kept
// revision: its kept request relabelled approved.
func keptApproved() *route.PlanningChange {
	return &route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonApproved,
		From: []string{route.PlanningSuperseded}, FromReason: route.PlanningReasonKept}
}

// TestKeptRelabelOnlyEndsAKeptRequest: the relabel of an approval of
// the kept revision leaves a request superseded for another reason as
// it is.
func TestKeptRelabelOnlyEndsAKeptRequest(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	readyPlan(t, owner, ws)
	cancel := &route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled,
		From: route.PlanningAnswered}
	complete(t, owner, "c1", planningDecision("c1", route.Act, cancel))
	complete(t, owner, "a1", planningDecision("a1", route.Act, keptApproved()))
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled)
}

// TestKeepPlanRefusedAtCommit: a keep whose revision a newer one
// replaced, or once a revision is approved, between its decision and
// its commit is refused as the router would now refuse it (plan-changed,
// plan-approved), with none of its writes: no keep, the request still
// answered and the task still waiting on the owner.
func TestKeepPlanRefusedAtCommit(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  func(t *testing.T, owner, ws *store.Store)
		outcome route.Outcome
		reason  string
	}{
		{"a newer revision", func(t *testing.T, _, ws *store.Store) {
			if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Newer"), planAuthor, ""); err != nil {
				t.Fatal(err)
			}
		}, route.Stale, route.ReasonPlanChanged},
		{"approved meanwhile", func(t *testing.T, owner, _ *store.Store) {
			complete(t, owner, "a0", route.Decision{Outcome: route.Act, DeliveryKey: "command/task/5/a0",
				Plan:     &route.PlanApproval{Task: transcriptTask, Revision: 1, By: "command/task/5/a0"},
				Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act}}})
		}, route.Ignore, route.ReasonPlanApproved},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner, ws, _ := planningWorld(t)
			readyPlan(t, owner, ws)
			c.change(t, owner, ws)
			got := complete(t, owner, "k1", keepDecision("k1", 1))
			if got.Outcome != c.outcome || got.Reason != c.reason || got.PlanKept != nil || got.StatusChange != nil {
				t.Errorf("keep %+v, want %s/%s with no writes", got, c.outcome, c.reason)
			}
			expectNotKept(t, ws)
			expectPlanning(t, ws, "r1", route.PlanningReady, "")
			if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
				t.Errorf("status %q, want waiting_on_you", got)
			}
		})
	}
}

// TestCancelOfAFailedRequest: the failed panel's Keep for later (a
// cancel-planning From failed) ends the failed request as cancelled,
// the task left in the backlog; a cancel From failed of a request that
// is not failed changes nothing.
func TestCancelOfAFailedRequest(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	requestPlan(t, owner, "r1")
	cancelFailed := &route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled,
		From: []string{route.PlanningFailed}}
	complete(t, owner, "c0", planningDecision("c0", route.Act, cancelFailed))
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
	planReply(t, ws, "r1", false)
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonTurnEnded)
	complete(t, owner, "c1", planningDecision("c1", route.Act, cancelFailed))
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled)
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
}
