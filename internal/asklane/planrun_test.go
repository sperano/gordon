package asklane

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	gevent "github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// busyJournal is a Session journal with another ask's turn under way.
func busyJournal() []event {
	return []event{{Type: evUserMessage, TurnID: "turn-1", RequestID: "other"}, {Type: evTurnStarted, TurnID: "turn-1"}}
}

// planRunsOn makes h's executor run the plans of project gordon (spec's)
// in their own Kelos Task, and no other project's.
func planRunsOn(h *harness) {
	h.ex.PlanRuns = func(project string) bool { return project == "gordon" }
}

// planRunNotice is the notice of spec's planning request handed to a
// plan run.
var planRunNotice = store.TranscriptEntry{TaskID: 2077, Source: store.SourceGordon, Kind: store.KindNotice,
	Author: noticeAuthor, Detail: PlanRunDetail, Ref: sessionName,
	Key:  store.AskHoldKey(sessionName, askValue) + "plan-run",
	Body: "Session ask-gordon is busy: the plan runs in its own Kelos Task instead."}

// TestBusySessionHandsAPlanToARun: a planning request a Session busy
// with another turn holds back is handed to a plan run when its project
// runs plans so: the plan-run command carries the task, the request and
// the owner's text, a notice says so, and the ask is done with nothing
// posted, marked or recorded.
func TestBusySessionHandsAPlanToARun(t *testing.T) {
	rt := &fakeRuntime{journal: busyJournal(), onMessage: func(request) []event { panic("posted a handed request") }}
	h, _ := planHarness(rt)
	planRunsOn(h)
	if err := h.ex.Execute(context.Background(), planAction(t, "Keep it small.")); err != nil {
		t.Fatalf("err %v, want the ask done", err)
	}
	want := []gevent.Command{gevent.PlanRunCommand(2077, planRequest, "Keep it small.")}
	if !reflect.DeepEqual(h.store.plan.handOffs, want) {
		t.Errorf("hand-offs %+v\nwant %+v", h.store.plan.handOffs, want)
	}
	if !reflect.DeepEqual(h.store.notices, []store.TranscriptEntry{planRunNotice}) {
		t.Errorf("notices %+v\nwant %+v", h.store.notices, planRunNotice)
	}
	if len(rt.requests) != 1 || len(h.store.plan.marked) != 0 || len(h.store.plan.replies) != 0 {
		t.Errorf("requests %+v, marked %v, replies %+v; want the subscription alone", rt.requests,
			h.store.plan.marked, h.store.plan.replies)
	}
}

// TestHandedPlanIsDoneWhenRetried: an ask whose planning request was
// handed off already (a retry after its hand-off) is done before the
// Session is dialed: the request is no longer postable.
func TestHandedPlanIsDoneWhenRetried(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted a handed request") }}
	h, _ := planHarness(rt)
	h.store.plan.handed = map[string]bool{planRequest: true}
	planRunsOn(h)
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatalf("err %v, want the ask done", err)
	}
	if len(rt.requests) != 1 || len(h.store.plan.handOffs) != 0 {
		t.Errorf("requests %+v, hand-offs %+v; want the subscription alone", rt.requests, h.store.plan.handOffs)
	}
}

// TestLockedSessionHandsAPlanToARun: another ask holding the Session's
// lock past the attempt's wait makes it busy too: the planning request is
// handed off, with nothing dialed past the lock.
func TestLockedSessionHandsAPlanToARun(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{})
	planRunsOn(h)
	h.store.lockWaits = true
	h.ex.MaxWait = time.Nanosecond
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatalf("err %v, want the ask done", err)
	}
	if want := []gevent.Command{gevent.PlanRunCommand(2077, planRequest, "")}; !reflect.DeepEqual(h.store.plan.handOffs, want) {
		t.Errorf("hand-offs %+v\nwant %+v", h.store.plan.handOffs, want)
	}
}

// TestBusySessionKeepsAPlanWithoutPlanRuns: a project that does not run
// its plans in their own Kelos Task, or an executor told of none, keeps
// the planning request waiting for its busy Session, as before.
func TestBusySessionKeepsAPlanWithoutPlanRuns(t *testing.T) {
	for name, runs := range map[string]func(string) bool{
		"no plan runs":             nil,
		"another project's plans":  func(project string) bool { return project == "vigie" },
		"plan runs turned off now": func(string) bool { return false },
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := planHarness(&fakeRuntime{journal: busyJournal()})
			h.ex.PlanRuns = runs
			err := h.ex.Execute(context.Background(), planAction(t, ""))
			expectDeferred(t, err, reasonError{errBusy, "turn turn-1 (request other, running)"}, LimitSession)
			if len(h.store.plan.handOffs) != 0 {
				t.Errorf("hand-offs %+v, want none", h.store.plan.handOffs)
			}
		})
	}
}

// TestBusySessionKeepsAPostedPlan: a request marked planning (posted, or
// about to be, by an earlier attempt) is never handed off: the store
// refuses it, and the ask waits for its Session.
func TestBusySessionKeepsAPostedPlan(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{journal: busyJournal()})
	planRunsOn(h)
	h.store.plan.marked = []string{planRequest}
	err := h.ex.Execute(context.Background(), planAction(t, ""))
	expectDeferred(t, err, reasonError{errBusy, "turn turn-1 (request other, running)"}, LimitSession)
	if len(h.store.plan.handOffs) != 1 || len(h.store.notices) != 1 || h.store.notices[0].Detail != HoldDetail {
		t.Errorf("hand-offs %+v, notices %+v; want one refused hand-off and the busy hold", h.store.plan.handOffs,
			h.store.notices)
	}
}

// TestPlanHandOffFails: a hand-off the store fails fails the attempt,
// retried, with nothing posted.
func TestPlanHandOffFails(t *testing.T) {
	rt := &fakeRuntime{journal: busyJournal(), onMessage: func(request) []event { panic("posted") }}
	h, _ := planHarness(rt)
	planRunsOn(h)
	h.store.plan.handErr = errDown
	err := h.ex.Execute(context.Background(), planAction(t, ""))
	if !errors.Is(err, errDown) || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want %v, retried", err, errDown)
	}
	if _, deferred := outcome.AsDeferral(err); deferred {
		t.Errorf("err %v deferred, want a failed attempt", err)
	}
}

// TestPlanHandOffNoticeFails: a notice the store fails after the
// hand-off fails the attempt; its retry finds the request handed and is
// done.
func TestPlanHandOffNoticeFails(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{journal: busyJournal()})
	planRunsOn(h)
	h.store.noticeErr = errDown
	if err := h.ex.Execute(context.Background(), planAction(t, "")); !errors.Is(err, errDown) {
		t.Fatalf("err %v, want %v", err, errDown)
	}
	if !h.store.plan.handed[planRequest] {
		t.Errorf("handed %v, want the request handed", h.store.plan.handed)
	}
}

// TestPlanMarkedBeforeItIsSent: a planning request is marked planning
// before its message is sent, so a send that fails leaves it marked:
// never handed to a plan run while it may be in the journal.
func TestPlanMarkedBeforeItIsSent(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{})
	h.ex.Dial = func(ctx context.Context, pod string) (Stream, error) {
		return &failingSend{fakeRuntime: fakeRuntime{ctx: ctx}}, nil
	}
	if err := h.ex.Execute(context.Background(), planAction(t, "")); !errors.Is(err, errDown) {
		t.Fatalf("err %v, want the send's %v", err, errDown)
	}
	if want := []string{planRequest}; !reflect.DeepEqual(h.store.plan.marked, want) {
		t.Errorf("marked %v, want %v", h.store.plan.marked, want)
	}
}

// failingSend is a runtime whose message send fails with errDown.
type failingSend struct{ fakeRuntime }

func (f *failingSend) Write(p []byte) (int, error) {
	if f.fakeRuntime.requests != nil {
		return 0, errDown
	}
	return f.fakeRuntime.Write(p)
}

// TestAskWaitsForItsTasksPlanRun: an ask on a task whose plan run is
// pending is held (deferred under LimitPlanRun, no attempt counted) with
// a notice saying why, never posted: the plan run has the task's
// conversation.
func TestAskWaitsForItsTasksPlanRun(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted beside the plan run") }}
	h := newHarness(readySession(), rt)
	h.store.plan.runActive = map[int64]bool{2077: true}
	err := h.ex.Execute(context.Background(), askAction(t))
	expectDeferred(t, err, errPlanRunning, LimitPlanRun)
	want := "The ask is held: the task's plan runs in its own Kelos Task, which has the task's conversation; the " +
		"ask follows once it ends."
	if len(h.store.notices) != 1 || h.store.notices[0].Detail != HoldDetail || h.store.notices[0].Body != want {
		t.Errorf("notices %+v, want the hold %q", h.store.notices, want)
	}
	if len(h.dialed) != 0 {
		t.Errorf("dialed %v, want nothing", h.dialed)
	}
}

// TestAskPostedOnceItsTasksPlanRunEnded: another task's plan run, or none,
// holds nothing back.
func TestAskPostedOnceItsTasksPlanRunEnded(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	h.store.plan.runActive = map[int64]bool{9: true}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestPlanRunReadFails: a failed read of the task's plan run fails the
// attempt, retried, with nothing posted.
func TestPlanRunReadFails(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: func(request) []event { panic("posted") }})
	h.store.plan.activeErr = errDown
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errDown) || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want %v, retried", err, errDown)
	}
}

// TestPlanRequestNeverWaitsForAPlanRun: a planning request is not held by
// its task's plan run read (it is the request the run settles), nor is a
// chat.
func TestPlanRequestNeverWaitsForAPlanRun(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	h.store.plan.runActive = map[int64]bool{2077: true}
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatal(err)
	}
	if len(h.store.plan.replies) != 1 {
		t.Errorf("plan replies %+v, want the Session's", h.store.plan.replies)
	}
}

var _ PlanRunStore = (*store.Store)(nil)
