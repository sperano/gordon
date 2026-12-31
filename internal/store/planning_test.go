package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// planReplyKey is the reply key of request's ask on the transcript task.
func planReplyKey(request string) string { return "ask/ask-gordon/5/" + request }

// planningDecision is a task command's decision on the transcript task
// acting (or with outcome) with planning write c.
func planningDecision(key string, outcome route.Outcome, c *route.PlanningChange) route.Decision {
	return route.Decision{Outcome: outcome, DeliveryKey: "command/task/5/" + key, Planning: c,
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: outcome}}}
}

// planningWorld is the transcript task, a do task in the backlog, with
// the owner's store and the worker role's.
func planningWorld(t *testing.T) (owner, ws *store.Store, dbURL string) {
	t.Helper()
	owner, dbURL = storetest.Open(t)
	ws = workerStore(t, owner, dbURL)
	seedAnsweredTask(t, dbURL, store.StatusBacklog, store.ModeDo, "")
	return owner, ws, dbURL
}

// requestPlan completes a plan-now of request on the transcript task.
func requestPlan(t *testing.T, s *store.Store, request string) {
	t.Helper()
	complete(t, s, request, planningDecision(request, route.Act,
		&route.PlanningChange{Task: transcriptTask, Request: request}))
}

// expectPlanning checks the transcript task's planning.
func expectPlanning(t *testing.T, s *store.Store, request, state, reason string) {
	t.Helper()
	got, err := s.PlanningStateOf(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.PlanOf(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	switch p := plan.Planning; {
	case got.Request != request || got.State != state:
		t.Errorf("planning %+v, want request %q in %q", got, request, state)
	case p == nil || p.Request != request || p.State != state || p.Reason != reason || p.RequestedAt.IsZero() ||
		p.UpdatedAt.Before(p.RequestedAt):
		t.Errorf("planning record %+v, want %q in %q for %q", p, request, state, reason)
	}
}

// planReply records request's reply on the transcript task as ws.
func planReply(t *testing.T, ws *store.Store, request string, completed bool) {
	t.Helper()
	if err := ws.RecordPlanReply(ctx, askReply(planReplyKey(request)), request, completed); err != nil {
		t.Fatal(err)
	}
}

// replyDetail is the detail of the transcript task's entry keyed key.
func replyDetail(t *testing.T, dbURL, key string) string {
	t.Helper()
	var detail string
	storetest.QueryRow(t, dbURL, `SELECT detail FROM transcript_entries WHERE key = $1`, []any{key}, &detail)
	return detail
}

// TestPlanningNeverRequested: a task never planned reads no planning.
func TestPlanningNeverRequested(t *testing.T) {
	owner, _, _ := planningWorld(t)
	if got, err := owner.PlanningStateOf(ctx, transcriptTask); err != nil || got != (route.PlanningState{}) {
		t.Errorf("planning %+v, %v; want none", got, err)
	}
	if plan, err := owner.PlanOf(ctx, transcriptTask); err != nil || plan.Planning != nil {
		t.Errorf("plan %+v, %v; want no planning", plan, err)
	}
}

// TestPlanRequestAnsweredWithAPlan: a plan-now records its request
// waiting; posted, it is planning; its plan proposed under the request
// and its reply recorded, the plan is ready and the task waits on the
// owner, notified once however often the reply is recorded.
func TestPlanRequestAnsweredWithAPlan(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
	if ok, err := ws.PlanningPostable(ctx, transcriptTask, "r1"); err != nil || !ok {
		t.Fatalf("postable %v, %v; want the waiting request", ok, err)
	}
	if ok, err := ws.PlanningPending(ctx, transcriptTask, "r1"); err != nil || !ok {
		t.Fatalf("pending %v, %v; want the waiting request", ok, err)
	}
	if ok, err := ws.PlanningPending(ctx, transcriptTask, "r0"); err != nil || ok {
		t.Fatalf("pending %v, %v; want another request refused", ok, err)
	}
	if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningActive, "")
	if ok, err := ws.PlanningPending(ctx, transcriptTask, "r1"); err != nil || !ok {
		t.Fatalf("pending %v, %v; want the request under way", ok, err)
	}
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Italian"), planAuthor, "r1"); err != nil {
		t.Fatalf("ProposePlan under the request: %v", err)
	}
	planReply(t, ws, "r1", true)
	planReply(t, ws, "r1", true)
	expectPlanning(t, ws, "r1", route.PlanningReady, "")
	if ok, err := ws.PlanningPending(ctx, transcriptTask, "r1"); err != nil || ok {
		t.Errorf("pending %v, %v; want the answered request refused", ok, err)
	}
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Errorf("status %q, want waiting_on_you", got)
	}
	if got := notificationsAfter(t, dbURL, 0); !slices.Equal(got, []string{"waiting_on_you unread"}) {
		t.Errorf("notifications %v, want one", got)
	}
	if got := replyDetail(t, dbURL, planReplyKey("r1")); got != "ask" {
		t.Errorf("reply detail %q, want ask", got)
	}
}

// TestPlanRequestAnsweredWithQuestions: a reply with no revision since
// the request (an earlier revision does not count) needs the owner's
// answer, the task waiting on the owner.
func TestPlanRequestAnsweredWithQuestions(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	propose(t, owner, transcriptTask, taskRevision("Earlier"))
	requestPlan(t, owner, "r1")
	planReply(t, ws, "r1", true)
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Errorf("status %q, want waiting_on_you", got)
	}
}

// TestPlanRequestTurnEnded: a reply whose turn did not complete fails
// the request; the task stays in the backlog, and the owner is notified.
func TestPlanRequestTurnEnded(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	planReply(t, ws, "r1", false)
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonTurnEnded)
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
	if got := notificationsAfter(t, dbURL, 0); !slices.Equal(got, []string{"waiting_on_you unread"}) {
		t.Errorf("notifications %v, want one", got)
	}
}

// TestCancelledPlanningArchivesTheLateReply: a cancelled request is no
// longer posted, proposes no plan, and its late reply is archived as
// superseded: no status change, no notification, the request left
// cancelled.
func TestCancelledPlanningArchivesTheLateReply(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	complete(t, owner, "c1", planningDecision("c1", route.Act,
		&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled}))
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled)
	if ok, err := ws.PlanningPostable(ctx, transcriptTask, "r1"); err != nil || ok {
		t.Errorf("postable %v, %v; want the cancelled request refused", ok, err)
	}
	if ok, err := ws.PlanningPending(ctx, transcriptTask, "r1"); err != nil || ok {
		t.Errorf("pending %v, %v; want the cancelled request refused", ok, err)
	}
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Late"), planAuthor, "r1"); !errors.Is(err,
		store.ErrPlanningSuperseded) {
		t.Errorf("ProposePlan = %v, want ErrPlanningSuperseded", err)
	}
	planReply(t, ws, "r1", true)
	if got := replyDetail(t, dbURL, planReplyKey("r1")); got != store.SupersededDetail {
		t.Errorf("reply detail %q, want %q", got, store.SupersededDetail)
	}
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonCancelled)
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
	if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
		t.Errorf("notifications %v, want none", got)
	}
}

// TestClosedTaskArchivesTheLateReply: a task closed, archived or
// deleted while its request is pending (the close superseding it, or
// not) archives the late reply as superseded and never reopens: its
// status stays, and a request still pending is superseded as closed.
func TestClosedTaskArchivesTheLateReply(t *testing.T) {
	for _, c := range []struct {
		name, close string
		status      store.TaskStatus
	}{
		{"done", `UPDATE tasks SET status = 'done' WHERE id = $1`, store.StatusDone},
		{"wont_do", `UPDATE tasks SET status = 'wont_do' WHERE id = $1`, store.StatusWontDo},
		{"archived", `UPDATE tasks SET archived_at = now() WHERE id = $1`, store.StatusBacklog},
		{"deleted", `UPDATE tasks SET deleted_at = now() WHERE id = $1`, store.StatusBacklog},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner, ws, dbURL := planningWorld(t)
			requestPlan(t, owner, "r1")
			if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
				t.Fatal(err)
			}
			storetest.Exec(t, dbURL, c.close, int64(transcriptTask))
			planReply(t, ws, "r1", true)
			if got := replyDetail(t, dbURL, planReplyKey("r1")); got != store.SupersededDetail {
				t.Errorf("reply detail %q, want %q", got, store.SupersededDetail)
			}
			expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonClosed)
			if got := rowStatus(t, dbURL); got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
			if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
				t.Errorf("notifications %v, want none", got)
			}
		})
	}
}

// rowStatus is the transcript task row's status, whether or not it is
// archived or deleted.
func rowStatus(t *testing.T, dbURL string) store.TaskStatus {
	t.Helper()
	var status string
	storetest.QueryRow(t, dbURL, `SELECT status FROM tasks WHERE id = $1`, []any{int64(transcriptTask)}, &status)
	return store.TaskStatus(status)
}

// TestStartedTaskArchivesTheLateReply: a task started while its request
// is pending archives its late reply, the request superseded as started.
func TestStartedTaskArchivesTheLateReply(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'running' WHERE id = $1`, int64(transcriptTask))
	planReply(t, ws, "r1", true)
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonStarted)
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Errorf("status %q, want running", got)
	}
}

// TestSupersedeEndsOnlyAnOpenRequest: a supersede ends an open request
// (From narrows it: an approval's only a pending one), never a failed
// one; a decision that did not act writes no planning.
func TestSupersedeEndsOnlyAnOpenRequest(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	requestPlan(t, owner, "r1")
	complete(t, owner, "x1", planningDecision("x1", route.Ignore,
		&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonCancelled}))
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
	planReply(t, ws, "r1", true)
	complete(t, owner, "a1", planningDecision("a1", route.Act, &route.PlanningChange{Task: transcriptTask,
		Reason: route.PlanningReasonApproved, From: route.PlanningPending}))
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	complete(t, owner, "s1", planningDecision("s1", route.Dispatch,
		&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonStarted}))
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonStarted)
	complete(t, owner, "c1", planningDecision("c1", route.Act,
		&route.PlanningChange{Task: transcriptTask, Reason: route.PlanningReasonClosed}))
	expectPlanning(t, ws, "r1", route.PlanningSuperseded, route.PlanningReasonStarted)
}

// TestSupersedeOfAPendingRequest: an approval (From pending) and a close
// each supersede a pending request for their own reason, and a pending
// cancel (From pending) leaves an answered one.
func TestSupersedeOfAPendingRequest(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		from         []string
	}{
		{"approved", route.PlanningReasonApproved, route.PlanningPending},
		{"closed", route.PlanningReasonClosed, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner, ws, _ := planningWorld(t)
			requestPlan(t, owner, "r1")
			complete(t, owner, "e1", planningDecision("e1", route.Act,
				&route.PlanningChange{Task: transcriptTask, Reason: c.reason, From: c.from}))
			expectPlanning(t, ws, "r1", route.PlanningSuperseded, c.reason)
		})
	}
	t.Run("answered before a pending cancel", func(t *testing.T) {
		owner, ws, _ := planningWorld(t)
		requestPlan(t, owner, "r1")
		planReply(t, ws, "r1", true)
		complete(t, owner, "c1", planningDecision("c1", route.Act, &route.PlanningChange{Task: transcriptTask,
			Reason: route.PlanningReasonCancelled, From: route.PlanningPending}))
		expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
	})
}

// TestProposePlanRefusedOnceNoLongerPending: a plan proposed under a
// request answered, failed or replaced by a newer one is refused.
func TestProposePlanRefusedOnceNoLongerPending(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, owner, ws *store.Store){
		"answered": func(t *testing.T, _, ws *store.Store) { planReply(t, ws, "r1", true) },
		"failed":   func(t *testing.T, _, ws *store.Store) { planReply(t, ws, "r1", false) },
		// The store replaces even a pending request (the router refuses
		// that plan-now): r1's plan is refused for its request alone.
		"replaced": func(t *testing.T, owner, _ *store.Store) { requestPlan(t, owner, "r2") },
	} {
		t.Run(name, func(t *testing.T) {
			owner, ws, _ := planningWorld(t)
			requestPlan(t, owner, "r1")
			end(t, owner, ws)
			if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Late"), planAuthor, "r1"); !errors.Is(err,
				store.ErrPlanningSuperseded) {
				t.Errorf("ProposePlan = %v, want ErrPlanningSuperseded", err)
			}
		})
	}
}

// TestSessionUnavailableFailsTheRequest: a planning request's ask
// dead-lettered (its Session unavailable) fails the request, the task
// left in the backlog; a new plan-now on the same task is a new request,
// waiting, its reason cleared, and the failed one's late reply is
// archived without touching it.
func TestSessionUnavailableFailsTheRequest(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	seedTaskAsk(t, dbURL, action.AskSession, "ask-gordon", "5/r1", store.ActionPending, `{"task":5,"plan_request":"r1"}`)
	c := claimAction(t, ws, "w")
	if err := ws.ActionFailed(ctx, c.Lease, "session ask-gordon not found"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningFailed, route.PlanningReasonUnavailable)
	if got := statusOf(t, ws); got != store.StatusBacklog {
		t.Errorf("status %q, want backlog", got)
	}
	requestPlan(t, owner, "r2")
	expectPlanning(t, ws, "r2", route.PlanningWaiting, "")
	if ok, err := ws.PlanningPostable(ctx, transcriptTask, "r1"); err != nil || ok {
		t.Errorf("postable r1 %v, %v; want the replaced request refused", ok, err)
	}
	planReply(t, ws, "r1", true)
	if got := replyDetail(t, dbURL, planReplyKey("r1")); got != store.SupersededDetail {
		t.Errorf("r1's reply detail %q, want %q", got, store.SupersededDetail)
	}
	expectPlanning(t, ws, "r2", route.PlanningWaiting, "")
}

// TestFailedOrdinaryAskLeavesThePlanning: an ordinary ask dead-lettered
// on a planned task changes nothing of its planning.
func TestFailedOrdinaryAskLeavesThePlanning(t *testing.T) {
	owner, ws, dbURL := planningWorld(t)
	requestPlan(t, owner, "r1")
	seedTaskAsk(t, dbURL, action.AskSession, "ask-gordon", "5/other", store.ActionPending, `{"task":5}`)
	c := claimAction(t, ws, "w")
	if err := ws.ActionFailed(ctx, c.Lease, "session failed"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
}

// TestMarkPlanningOnlyFromWaiting: MarkPlanning moves only its own
// waiting request.
func TestMarkPlanningOnlyFromWaiting(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	requestPlan(t, owner, "r1")
	if err := ws.MarkPlanning(ctx, transcriptTask, "other"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningWaiting, "")
	planReply(t, ws, "r1", true)
	if err := ws.MarkPlanning(ctx, transcriptTask, "r1"); err != nil {
		t.Fatal(err)
	}
	expectPlanning(t, ws, "r1", route.PlanningNeedsAnswer, "")
}

// TestProposePlanOutsideARequest: an ordinary ask's plan (no request) is
// proposed whatever the planning; a request never made is refused.
func TestProposePlanOutsideARequest(t *testing.T) {
	_, ws, _ := planningWorld(t)
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Ask"), planAuthor, ""); err != nil {
		t.Errorf("ordinary ask's plan: %v", err)
	}
	if _, err := ws.ProposePlan(ctx, transcriptTask, taskRevision("Ghost"), planAuthor, "never"); !errors.Is(err,
		store.ErrPlanningSuperseded) {
		t.Errorf("unknown request's plan = %v, want ErrPlanningSuperseded", err)
	}
}
