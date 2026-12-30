package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// askDelivery is the delivery of the transcript task's ask under request
// to session, of variant.
func askDelivery(session, request, variant string) store.AskDelivery {
	return store.AskDelivery{Key: "ask/" + session + "/5/" + request, TaskID: transcriptTask, Request: request,
		Session: session, Variant: variant}
}

// markDelivered marks each of ds delivered as ws.
func markDelivered(t *testing.T, ws *store.Store, ds ...store.AskDelivery) {
	t.Helper()
	for _, d := range ds {
		if err := ws.MarkAskDelivered(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
}

// expectLive checks AskTokenLive of c with grace, as ws.
func expectLive(t *testing.T, ws *store.Store, c store.AskTokenClaim, grace time.Duration, want bool) {
	t.Helper()
	got, err := ws.AskTokenLive(ctx, c, grace)
	if err != nil || got != want {
		t.Errorf("AskTokenLive(%+v, %s) = %v, %v; want %v", c, grace, got, err, want)
	}
}

// answeredAgo moves the answer of the delivery keyed key back by ago,
// as the owner.
func answeredAgo(t *testing.T, dbURL, key string, ago time.Duration) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE ask_deliveries SET answered_at = now() - make_interval(secs => $2)
		WHERE key = $1`, key, ago.Seconds())
}

// TestAskTokenLiveWhileDeliveredAndUnanswered: an ask's token is live
// from its delivery until its reply, for its task, request and agent
// (any agent for a claim naming none); after the reply only within a
// grace, and not once the grace is past. Marking it delivered again
// keeps its answer.
func TestAskTokenLiveWhileDeliveredAndUnanswered(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	d := askDelivery("ask-gordon", "k1", "claude-opus")
	claim := store.AskTokenClaim{Task: transcriptTask, Request: "k1", Agent: "claude-opus"}
	expectLive(t, ws, claim, 0, false)
	markDelivered(t, ws, d)
	expectLive(t, ws, claim, 0, true)
	for name, c := range map[string]store.AskTokenClaim{
		"no agent":      {Task: transcriptTask, Request: "k1"},
		"other agent":   {Task: transcriptTask, Request: "k1", Agent: "codex"},
		"other request": {Task: transcriptTask, Request: "k2", Agent: "claude-opus"},
		"other task":    {Task: transcriptTask + 1, Request: "k1", Agent: "claude-opus"},
	} {
		t.Run(name, func(t *testing.T) { expectLive(t, ws, c, 0, name == "no agent") })
	}
	if err := ws.RecordAskReply(ctx, askReply(d.Key), nil); err != nil {
		t.Fatal(err)
	}
	expectLive(t, ws, claim, 0, false)
	expectLive(t, ws, claim, store.AskUploadGrace, true)
	markDelivered(t, ws, d)
	expectLive(t, ws, claim, 0, false)
	answeredAgo(t, dbURL, d.Key, store.AskUploadGrace+time.Minute)
	expectLive(t, ws, claim, store.AskUploadGrace, false)
}

// TestPlanReplyAnswersItsDelivery: a planning request's reply marks its
// delivery answered like an ask's.
func TestPlanReplyAnswersItsDelivery(t *testing.T) {
	owner, ws, _ := planningWorld(t)
	requestPlan(t, owner, "r1")
	d := askDelivery("ask-gordon", "r1", "claude-opus")
	d.Planning = true
	markDelivered(t, ws, d)
	claim := store.AskTokenClaim{Task: transcriptTask, Request: "r1", Agent: "claude-opus"}
	expectLive(t, ws, claim, 0, true)
	planReply(t, ws, "r1", true)
	expectLive(t, ws, claim, 0, false)
}

// TestFailedAskDeletesItsDelivery: dead-lettering an ask deletes the
// delivery under its reply's key, its token dead at once, and leaves
// another Session's; a failed action of another kind deletes none.
func TestFailedAskDeletesItsDelivery(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind action.Kind
		want []string
	}{
		{"ask", action.AskSession, []string{"ask-a"}},
		{"another kind", action.React, []string{"ask-a", "ask-b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, dbURL := storetest.Open(t)
			ws := workerStore(t, owner, dbURL)
			seedTaskAsk(t, dbURL, tc.kind, "ask-b", "5/k1", store.ActionPending, `{"task":5}`)
			markDelivered(t, ws, askDelivery("ask-a", "k1", "claude-opus"), askDelivery("ask-b", "k1", "codex"))
			c := claimAction(t, ws, "w")
			if err := ws.ActionFailed(ctx, c.Lease, "session failed"); err != nil {
				t.Fatal(err)
			}
			expectOpenSessions(t, ws, "k1", []string{"ask-a", "ask-b"}, tc.want)
		})
	}
}

// expectOpenSessions checks the Sessions of the transcript task's open
// deliveries under request among sessions, as ws.
func expectOpenSessions(t *testing.T, ws *store.Store, request string, sessions, want []string) {
	t.Helper()
	ds, err := ws.OpenAskDeliveries(ctx, transcriptTask, request, sessions)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, d := range ds {
		got = append(got, d.Session)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("open on %v: %v, want %v", sessions, got, want)
	}
}

// TestOpenAskDeliveries: the unanswered deliveries of a task's request on
// the Sessions named, by Session name, each as it was marked; none of
// another task, request or Session, nor one answered.
func TestOpenAskDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	b := askDelivery("ask-b", "k1", "codex")
	b.Planning = true
	other := askDelivery("ask-a", "k1", "claude-opus")
	other.Key, other.TaskID = "ask/ask-a/6/k1", transcriptTask+1
	markDelivered(t, ws, b, askDelivery("ask-a", "k1", "claude-opus"), askDelivery("ask-c", "k1", "gpt-sol"),
		askDelivery("ask-d", "k1", "claude-opus"), askDelivery("ask-a", "k2", "claude-opus"), other)
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-d/5/k1"), nil); err != nil {
		t.Fatal(err)
	}
	ds, err := ws.OpenAskDeliveries(ctx, transcriptTask, "k1", []string{"ask-b", "ask-a", "ask-d", "ask-x"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []store.AskDelivery{askDelivery("ask-a", "k1", "claude-opus"), b}; !reflect.DeepEqual(ds, want) {
		t.Errorf("OpenAskDeliveries = %+v, want %+v", ds, want)
	}
	expectOpenSessions(t, ws, "k1", nil, []string{})
}

// TestPruneAskDeliveries: the deliveries answered past the grace go; one
// answered within it and an unanswered one stay.
func TestPruneAskDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	old, recent, open := askDelivery("ask-a", "k1", "x"), askDelivery("ask-b", "k1", "x"), askDelivery("ask-c", "k1", "x")
	markDelivered(t, ws, old, recent, open)
	for _, key := range []string{old.Key, recent.Key} {
		if err := ws.RecordAskReply(ctx, askReply(key), nil); err != nil {
			t.Fatal(err)
		}
	}
	answeredAgo(t, dbURL, old.Key, store.AskUploadGrace+time.Minute)
	n, err := ws.PruneAskDeliveries(ctx, store.AskUploadGrace)
	if err != nil || n != 1 {
		t.Fatalf("PruneAskDeliveries = %d, %v; want 1", n, err)
	}
	var keys []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(key ORDER BY key) FROM ask_deliveries`, nil, &keys)
	if want := []string{recent.Key, open.Key}; !reflect.DeepEqual(keys, want) {
		t.Errorf("kept %v, want %v", keys, want)
	}
}
