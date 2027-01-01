package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planRequest is the planning request of planAction: the key of the
// plan-now whose ask it is (askValue's).
const planRequest = "k1"

// planNowWant is the instructions a planning request carries between its
// header lines and the owner's text.
const planNowWant = "Plan Now: read the task, its transcript (owner's notes: the later wins), attachments and the code " +
	"you need, then call propose_plan. Be terse: a third fewer words than you would otherwise write. Give " +
	"title, brief, outcome, scope, exclusions, acceptance criteria with verification, assumptions, and open " +
	"questions only when the answer would materially change the work. Omit empty fields, never repeat text " +
	"across fields or restate the description, one short line per list item. Prefer one task when one pull " +
	"request can deliver and verify the outcome; split only for independently reviewable outcomes, a necessary " +
	"order or independent work. Pick agent, effort, cores and memory from list_agents with a one-sentence " +
	"rationale: Sonnet only for very safe work (mechanical edits, docs, a pattern copied exactly with no state, concurrency or cross-file invariants), else Opus. " +
	"When a question blocks any sensible plan, ask it instead of proposing. " +
	"When the task was filed in the wrong project, move it with move_task and propose no plan: Gordon then plans it again in that project's Session, once per Plan Now, with the owner's text; your reply only says where it moved. When the owner's text asks for another task, file it with create_task and relate it with set_relation, once list_relations shows it, as blocked_by or blocking as asked. This request cannot start, approve or close anything. Your reply, shown beside the plan, is at most " +
	"two short lines and never restates it; say why only when the work is split; when a question blocks the plan, the reply is that question alone. The owner's text, when " +
	"there is one, follows."

// planSpec is spec as a planning request's.
func planSpec(text string) route.AskSpec {
	s := spec
	s.Text, s.PlanRequest = text, planRequest
	return s
}

func planAction(t *testing.T, text string) action.Action {
	t.Helper()
	raw, err := json.Marshal(planSpec(text))
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.AskSession, action.KelosSession(route.KelosNamespace, sessionName), askValue)
	a.Detail = string(raw)
	return a
}

// planHarness is a harness whose planning request is pending, with
// fakeTokens.
func planHarness(rt *fakeRuntime) (*harness, *fakeTokens) {
	h := newHarness(readySession(), rt)
	h.store.plan.pending = map[string]bool{planRequest: true}
	tokens := &fakeTokens{}
	h.ex.Tokens = tokens
	return h, tokens
}

// TestPlanNowMessage: a planning request puts the planning rules (and
// none of ask-first's demand for subtasks) before the owner's text, or
// alone without one, after the header lines the Session's hook reads.
func TestPlanNowMessage(t *testing.T) {
	head := "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):\n\n"
	for _, c := range []struct {
		name, text, want string
	}{
		{"with the owner's text", "Keep the CLI in English.", head + planNowWant + "\n\nKeep the CLI in English."},
		{"without a text", "", head + planNowWant},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Message(planSpec(c.text), 2077, "k1", false); got != c.want {
				t.Errorf("Message = %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestPlanRequestPostedAndAnswered: a pending planning request is posted
// once its planning token (never an ask token) is minted, with the token
// line but not the token, marked planning once
// posted, and its reply settles the request (RecordPlanReply), never as
// an ordinary ask's answer.
func TestPlanRequestPostedAndAnswered(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h, tokens := planHarness(rt)
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"plan:2077/claude-opus/k1"}; !reflect.DeepEqual(tokens.minted, want) {
		t.Errorf("minted %v, want %v", tokens.minted, want)
	}
	if len(rt.requests) != 2 || !containsLine(rt.requests[1].Text,
		"Read it with the gordon MCP tools (task_id 2077); the Session's hook hands this ask's token to the gordon "+
			"server.") {
		t.Fatalf("requests %+v, want the message with the token line", rt.requests)
	}
	if want := []string{planRequest}; !reflect.DeepEqual(h.store.plan.marked, want) {
		t.Errorf("marked %v, want %v", h.store.plan.marked, want)
	}
	want := []fakePlanReply{{entry: reply("ask", "First.\n\nSecond."), request: planRequest, completed: true}}
	if !reflect.DeepEqual(h.store.plan.replies, want) {
		t.Errorf("plan replies %+v\nwant %+v", h.store.plan.replies, want)
	}
	if len(h.store.entries) != 0 || len(h.store.answers) != 0 {
		t.Errorf("ask replies %+v, answers %+v; want none", h.store.entries, h.store.answers)
	}
}

// TestPlanRequestTurnEnded: a turn that does not complete is recorded
// with its status and settles the request as not completed.
func TestPlanRequestTurnEnded(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{onMessage: answer("turn-1", StatusInterrupted)})
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatal(err)
	}
	want := []fakePlanReply{{entry: reply("ask interrupted", "First.\n\nSecond."), request: planRequest}}
	if !reflect.DeepEqual(h.store.plan.replies, want) {
		t.Errorf("plan replies %+v\nwant %+v", h.store.plan.replies, want)
	}
}

// TestPlanRequestNoLongerPending: a planning request the owner ended
// before it was posted (cancelled, started, closed) is done with nothing
// sent, marked or recorded.
func TestPlanRequestNoLongerPending(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted a superseded request") }}
	h, _ := planHarness(rt)
	h.store.plan.pending = nil
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatalf("err %v, want the request done", err)
	}
	if len(rt.requests) != 1 || len(h.store.plan.marked) != 0 || len(h.store.plan.replies) != 0 {
		t.Errorf("requests %+v, marked %v, replies %+v; want the subscription alone", rt.requests,
			h.store.plan.marked, h.store.plan.replies)
	}
}

// TestPlanRequestPostedThenSuperseded: a request already posted (found
// in the journal) is not sent again even once superseded, and is marked
// planning (the store leaves a request no longer waiting): its reply is
// still recorded, for the store to archive as superseded.
func TestPlanRequestPostedThenSuperseded(t *testing.T) {
	rt := &fakeRuntime{journal: answer("turn-3", StatusCompleted)(request{RequestID: requestID}),
		onMessage: func(request) []event { panic("posted twice") }}
	h, _ := planHarness(rt)
	h.store.plan.pending = nil
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatal(err)
	}
	if want := []string{planRequest}; !reflect.DeepEqual(h.store.plan.marked, want) {
		t.Errorf("marked %v, want %v", h.store.plan.marked, want)
	}
	want := []fakePlanReply{{entry: reply("ask", "First.\n\nSecond."), request: planRequest, completed: true}}
	if !reflect.DeepEqual(h.store.plan.replies, want) {
		t.Errorf("plan replies %+v\nwant %+v", h.store.plan.replies, want)
	}
}

// TestPlanRequestPostableReadFails: a failed planning read fails the
// attempt (retried) with nothing sent.
func TestPlanRequestPostableReadFails(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted without its planning read") }}
	h, _ := planHarness(rt)
	h.store.plan.postableErr = errDown
	err := h.ex.Execute(context.Background(), planAction(t, ""))
	if !errors.Is(err, errDown) || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want %v, retried", err, errDown)
	}
}

// TestPlanRequestSessionUnavailable: a Session missing, failed or
// suspended by its spec fails a planning request at once (permanent: its
// dead-letter fails the request, and the owner may ask again), its hold
// notice recorded; an ordinary ask is retried as before.
func TestPlanRequestSessionUnavailable(t *testing.T) {
	yes := true
	for name, edit := range map[string]func(*harness){
		"missing": func(h *harness) {
			h.kelos.getErr = &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
		},
		"failed": func(h *harness) { h.kelos.session.Status.Phase = kelos.SessionFailed },
		"suspended by its spec": func(h *harness) {
			h.kelos.session = idleSession()
			h.kelos.session.Spec.Suspend = &yes
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := planHarness(&fakeRuntime{})
			edit(h)
			if err := h.ex.Execute(context.Background(), planAction(t, "")); !outcome.IsPermanent(err) {
				t.Errorf("planning request: err %v, want permanent", err)
			}
			if len(h.store.notices) != 1 {
				t.Errorf("notices %+v, want the hold notice", h.store.notices)
			}
			plain, _ := planHarness(&fakeRuntime{})
			edit(plain)
			if err := plain.ex.Execute(context.Background(), askAction(t)); err == nil || outcome.IsPermanent(err) {
				t.Errorf("ordinary ask: err %v, want retried", err)
			}
		})
	}
}

// TestPlanRequestWaitsForABusySession: a Session busy with another turn
// defers a planning request as any ask (waiting for the Session), never
// fails it.
func TestPlanRequestWaitsForABusySession(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evUserMessage, TurnID: "turn-1", RequestID: "other"},
		{Type: evTurnStarted, TurnID: "turn-1"}}}
	h, _ := planHarness(rt)
	err := h.ex.Execute(context.Background(), planAction(t, ""))
	if _, deferred := outcome.AsDeferral(err); !deferred || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want deferred", err)
	}
	if len(h.store.plan.marked) != 0 || len(h.store.plan.replies) != 0 {
		t.Errorf("marked %v, replies %+v; want none", h.store.plan.marked, h.store.plan.replies)
	}
}

// TestPlanRequestWithoutAPlanningToken: an agent no planning token can be
// minted for gets no token at all, never an ask token with its writes.
func TestPlanRequestWithoutAPlanningToken(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h, tokens := planHarness(rt)
	a := planAction(t, "")
	s := planSpec("")
	s.Variant = "claude opus"
	raw, _ := json.Marshal(s)
	a.Detail = string(raw)
	if err := h.ex.Execute(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if len(tokens.minted) != 0 || len(rt.requests) != 2 ||
		rt.requests[1].Text != "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):\n\n"+planNowWant {
		t.Errorf("minted %v, requests %+v; want no token", tokens.minted, rt.requests)
	}
}

// containsLine reports whether text holds line as one of its lines.
func containsLine(text, line string) bool { return slices.Contains(strings.Split(text, "\n"), line) }

var _ PlanStore = (*store.Store)(nil)
