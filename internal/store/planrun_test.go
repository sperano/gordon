package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// planRunName is the transcript task's plan run of the tests.
const planRunName = "grdn-5-gordon-plan-0123abcd"

// handOff hands request to a plan run as ws, reporting whether it was.
func handOff(t *testing.T, ws *store.Store, request string) bool {
	t.Helper()
	handed, err := ws.HandPlanToRun(ctx, event.PlanRunCommand(transcriptTask, request, "Keep it small."))
	if err != nil {
		t.Fatal(err)
	}
	return handed
}

// handedDirectly marks the transcript task's request handed, as a
// hand-off does, without queueing its command (which a later complete
// would claim).
func handedDirectly(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE task_planning SET handed = true WHERE task_id = $1`, int64(transcriptTask))
}

// planRunsQueued counts the plan-run deliveries queued for request, each
// checked to be Gordon's own synthetic row.
func planRunsQueued(t *testing.T, dbURL, request string) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1 AND headers->>$2 = $3`,
		[]any{event.PlanRunCommand(transcriptTask, request, "").DeliveryKey(), store.SyntheticHeader,
			store.SyntheticPlanRun}, &n)
	return n
}

// markRun completes a plan-run decision of request (its delivery keyed
// key), dispatching planRunName.
func markRun(t *testing.T, s *store.Store, key, request string) {
	t.Helper()
	complete(t, s, key, planningDecision(key, route.Act,
		&route.PlanningChange{Task: transcriptTask, Request: request, Run: planRunName}))
}

// expectPlanState checks the planning a command reads.
func expectPlanState(t *testing.T, s *store.Store, want route.PlanningState) {
	t.Helper()
	got, err := s.PlanningStateOf(ctx, transcriptTask)
	if err != nil || got != want {
		t.Errorf("planning state %+v, %v; want %+v", got, err, want)
	}
}

// TestPlanHandedToARun: a waiting request is handed off once, its
// plan-run queued once as Gordon's own row however often it is handed;
// it is no longer postable, and its task's plan run is pending.
func TestPlanHandedToARun(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	if !handOff(t, ws, "r1") || !handOff(t, ws, "r1") {
		t.Fatal("hand-off refused, want the waiting request handed")
	}
	if n := planRunsQueued(t, dbURL, "r1"); n != 1 {
		t.Errorf("plan-runs queued %d, want 1", n)
	}
	expectPlanState(t, ws, route.PlanningState{Request: "r1", State: route.PlanningWaiting, Handed: true})
	if ok, err := ws.PlanningPostable(ctx, transcriptTask, "r1"); err != nil || ok {
		t.Errorf("postable %v, %v; want the handed request refused", ok, err)
	}
	if active, err := ws.PlanRunActive(ctx, transcriptTask); err != nil || !active {
		t.Errorf("plan run active %v, %v; want pending", active, err)
	}
}

// TestPlanNotHandedOff: a request marked planning (it may be in its
// Session's journal), one superseded, or another than the task's latest
// is never handed off, and queues nothing.
func TestPlanNotHandedOff(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *store.Store, *store.Store){
		"posted": func(t *testing.T, _, ws *store.Store) {
			if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
				t.Fatal(err)
			}
		},
		"cancelled": func(t *testing.T, owner, _ *store.Store) {
			complete(t, owner, "c1", planningDecision("c1", route.Act, &route.PlanningChange{Task: transcriptTask,
				Reason: route.PlanningReasonCancelled}))
		},
		"replaced": func(t *testing.T, owner, _ *store.Store) { requestPlan(t, owner, "r2") },
	} {
		t.Run(name, func(t *testing.T) {
			owner, ws, dbURL := planningWorld(t)
			requestPlan(t, owner, "r1")
			end(t, owner, ws)
			if handOff(t, ws, "r1") {
				t.Error("handed off, want the request kept")
			}
			if n := planRunsQueued(t, dbURL, "r1"); n != 0 {
				t.Errorf("plan-runs queued %d, want none", n)
			}
			if active, err := ws.PlanRunActive(ctx, transcriptTask); err != nil || active {
				t.Errorf("plan run active %v, %v; want none", active, err)
			}
		})
	}
}

// TestPlanRunMarksItsRequest: the plan-run's decision makes its handed
// request planning under its run; a run of a request not handed changes
// nothing.
func TestPlanRunMarksItsRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	markRun(t, owner, "run-1", "r1")
	expectPlanState(t, ws, route.PlanningState{Request: "r1", State: route.PlanningWaiting})
	handedDirectly(t, dbURL)
	markRun(t, owner, "run-2", "r1")
	expectPlanState(t, ws, route.PlanningState{Request: "r1", State: route.PlanningActive, Handed: true,
		Run: planRunName})
	expectPlanning(t, ws, "r1", route.PlanningActive, "")
	if active, err := ws.PlanRunActive(ctx, transcriptTask); err != nil || !active {
		t.Errorf("plan run active %v, %v; want under way", active, err)
	}
}

// TestPlanRunAnswers: a plan run's reply settles its request as a
// Session's does (a plan ready, the task waiting on the owner,
// notified), its entry recorded once.
func TestPlanRunAnswers(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	handedDirectly(t, dbURL)
	markRun(t, owner, "run-1", "r1")
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Italian"), planAuthor, "r1"); err != nil {
		t.Fatalf("ProposePlan under the plan run's request: %v", err)
	}
	for range 2 {
		if err := ws.RecordPlanRunReply(ctx, askReply("plan-run/"+planRunName), "r1", true); err != nil {
			t.Fatal(err)
		}
	}
	expectPlanning(t, ws, "r1", route.PlanningReady, "")
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Errorf("status %q, want waiting_on_you", got)
	}
	if got := notificationsAfter(t, dbURL, 0); !slices.Equal(got, []string{"waiting_on_you unread"}) {
		t.Errorf("notifications %v, want one", got)
	}
	if active, err := ws.PlanRunActive(ctx, transcriptTask); err != nil || active {
		t.Errorf("plan run active %v, %v; want ended", active, err)
	}
}

// TestPlanRunFailureFailsItsRequest: a plan run that did not succeed
// fails its request (run-failed), the task left in the backlog and the
// owner notified, as a Session turn that ended does.
func TestPlanRunFailureFailsItsRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	handedDirectly(t, dbURL)
	markRun(t, owner, "run-1", "r1")
	if err := ws.RecordPlanRunReply(ctx, askReply("plan-run/"+planRunName), "r1", false); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonRunFailed)
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
	if got := notificationsAfter(t, dbURL, 0); len(got) != 1 {
		t.Errorf("notifications %v, want one", got)
	}
}

// TestRefusedPlanRunFailsItsRequest: a plan run the decision refused
// (a reject) fails its handed request for the decision's reason all the
// same, and notifies the owner; the same failure of a request not handed
// changes nothing.
func TestRefusedPlanRunFailsItsRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	refused := func(key string) {
		complete(t, owner, key, planningDecision(key, route.Reject, route.PlanRunRefused(transcriptTask, "r1")))
	}
	refused("refused-1")
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
	handedDirectly(t, dbURL)
	refused("refused-2")
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonRunRefused)
	if got := notificationsAfter(t, dbURL, 0); len(got) != 1 {
		t.Errorf("notifications %v, want one", got)
	}
}

// TestGonePlanRunFailsItsRequest: a plan run's Task gone before it was
// seen finish fails its pending request (run-gone) once, notified once;
// a gone run of no request, or of a settled one, changes nothing.
func TestGonePlanRunFailsItsRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	handedDirectly(t, dbURL)
	markRun(t, owner, "run-1", "r1")
	if _, err := ws.ObserveRun(ctx, "grdn-5-gordon-impl-opus", 1, false, ""); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningActive, "")
	for range 2 {
		if _, err := ws.ObserveRun(ctx, planRunName, 1, false, ""); err != nil {
			t.Fatal(err)
		}
	}
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonRunGone)
	if got := notificationsAfter(t, dbURL, 0); len(got) != 1 {
		t.Errorf("notifications %v, want one", got)
	}
}

// TestNewPlanRequestIsOnItsSession: a new plan-now after a handed one
// is a request on its Session again: not handed, no run.
func TestNewPlanRequestIsOnItsSession(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	handedDirectly(t, dbURL)
	markRun(t, owner, "run-1", "r1")
	if err := ws.RecordPlanRunReply(ctx, askReply("plan-run/"+planRunName), "r1", false); err != nil {
		t.Fatal(err)
	}
	requestPlan(t, owner, "r2")
	expectPlanState(t, ws, route.PlanningState{Request: "r2", State: route.PlanningWaiting})
	if ok, err := ws.PlanningPostable(ctx, transcriptTask, "r2"); err != nil || !ok {
		t.Errorf("postable %v, %v; want the new request", ok, err)
	}
}

// TestDeadLetteredAskLeavesAHandedRequest: a planning request's ask
// dead-lettered after its hand-off leaves the request to its plan run.
func TestDeadLetteredAskLeavesAHandedRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	handedDirectly(t, dbURL)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-gordon", "5/r1", store.ActionPending, `{"task":5,"plan_request":"r1"}`)
	c := claimAction(t, ws, "w")
	if err := ws.ActionFailed(ctx, c.Lease, "session ask-gordon not found"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
}
