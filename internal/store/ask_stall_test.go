package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stallTarget is the ask Session's action target.
const stallTarget = "kelos-session/kelos-agents/session-hollingsworth"

// seedAsk queues an action of kind on target with value, in state, with
// last error lastError and attempts, queued age ago.
func seedAsk(t *testing.T, dbURL string, kind action.Kind, target, value, state, lastError string, attempts int,
	age time.Duration) {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('command', $1, 'command', 'vikunja/project/3', '{}', '{}') RETURNING id`,
		[]any{"seed/" + string(kind) + "/" + target + "/" + value}, &inbox)
	a := action.New(kind, action.Target(target), value)
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, value, family, state, last_error,
			attempts, created_at)
		VALUES ($1, $2, $3, $4, $5, 'task-command', $6, $7, $8, now() - make_interval(secs => $9))`,
		inbox, a.Key, string(a.Kind), string(a.Target), a.Value, state, lastError, attempts, age.Seconds())
}

// TestStalledAsks: the worker reads the ask-session actions not done,
// queued between the threshold and the lookback, without a stall
// notice, oldest first and up to the limit; a recorded notice (keyed as
// AskStallKey keys it) takes its ask out.
func TestStalledAsks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/old", store.ActionPending, "session busy", 0, 50*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/dead", store.ActionFailed, "gone", 20, 40*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/run", store.ActionRunning, "", 1, 30*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/amb", store.ActionAmbiguous, "", 2, 20*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/young", store.ActionPending, "", 0, 5*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/ancient", store.ActionPending, "", 0, 48*time.Hour)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "2445/done", "done", "", 0, time.Hour)
	seedAsk(t, dbURL, action.ChatSession, stallTarget, "chat", store.ActionPending, "", 0, time.Hour)
	seedAsk(t, dbURL, action.SubmitTask, "kelos/kelos-agents", "2445/task", store.ActionPending, "", 0, time.Hour)

	got, err := ws.StalledAsks(ctx, 15*time.Minute, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.StalledAsk{
		{Session: "session-hollingsworth", Value: "2445/old", State: store.ActionPending, LastError: "session busy"},
		{Session: "session-hollingsworth", Value: "2445/dead", State: store.ActionFailed, LastError: "gone", Attempts: 20},
		{Session: "session-hollingsworth", Value: "2445/run", State: store.ActionRunning, Attempts: 1},
		{Session: "session-hollingsworth", Value: "2445/amb", State: store.ActionAmbiguous, Attempts: 2},
	}
	if !reflect.DeepEqual(withoutTimes(t, got), want) {
		t.Fatalf("stalled %+v\nwant %+v", got, want)
	}

	notice := store.TranscriptEntry{TaskID: 2445, Source: store.SourceGordon,
		Kind: store.KindNotice, Detail: "ask-stalled", Key: store.AskStallKey("session-hollingsworth", "2445/old"),
		Body: "stalled"}
	if added, err := ws.AddKeyedEntry(ctx, notice); err != nil || !added {
		t.Fatalf("first notice: added %t, %v; want added", added, err)
	}
	if added, err := ws.AddKeyedEntry(ctx, notice); err != nil || added {
		t.Fatalf("same notice again: added %t, %v; want not added", added, err)
	}
	got, err = ws.StalledAsks(ctx, 15*time.Minute, 24*time.Hour, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := want[1:3]; !reflect.DeepEqual(withoutTimes(t, got), want) {
		t.Fatalf("after the notice, limited %+v\nwant %+v", got, want)
	}
}

// withoutTimes checks each ask's queue time is set and clears it.
func withoutTimes(t *testing.T, asks []store.StalledAsk) []store.StalledAsk {
	t.Helper()
	out := make([]store.StalledAsk, len(asks))
	for i, a := range asks {
		if a.CreatedAt.IsZero() {
			t.Errorf("ask %s: no queue time", a.Value)
		}
		a.CreatedAt = time.Time{}
		out[i] = a
	}
	return out
}

// TestAskStallKey: the key is the prefix, the Session and the value.
func TestAskStallKey(t *testing.T) {
	if got, want := store.AskStallKey("ask-gordon", "5/k1"), "ask-stalled/ask-gordon/5/k1"; got != want {
		t.Errorf("key %q, want %q", got, want)
	}
}

// TestOldestOpenAsks: the worker reads each ask kind's oldest action
// still tried (pending, running or ambiguous), leaving out done and
// dead-lettered ones and other kinds; a kind with none is absent.
func TestOldestOpenAsks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	got, err := ws.OldestOpenAsks(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty = %v, %v; want none", got, err)
	}
	seedAsk(t, dbURL, action.AskSession, stallTarget, "1/a", store.ActionPending, "", 0, 10*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "1/b", store.ActionAmbiguous, "", 0, 30*time.Minute)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "1/c", store.ActionFailed, "", 0, 5*time.Hour)
	seedAsk(t, dbURL, action.AskSession, stallTarget, "1/d", "done", "", 0, 6*time.Hour)
	seedAsk(t, dbURL, action.ChatSession, stallTarget, "chat", store.ActionRunning, "", 0, 2*time.Minute)
	seedAsk(t, dbURL, action.SubmitTask, "kelos/kelos-agents", "x", store.ActionPending, "", 0, 9*time.Hour)
	// The ambiguous ask is the oldest open one.
	expectOldest(t, ws, map[string]time.Duration{string(action.AskSession): 30 * time.Minute,
		string(action.ChatSession): 2 * time.Minute})

	// A pending ask older than it is now the oldest.
	seedAsk(t, dbURL, action.AskSession, stallTarget, "1/e", store.ActionPending, "", 0, 40*time.Minute)
	expectOldest(t, ws, map[string]time.Duration{string(action.AskSession): 40 * time.Minute,
		string(action.ChatSession): 2 * time.Minute})
}

// expectOldest checks the ages read, on the server's clock a moment
// after the seed: within a minute of want, for want's kinds only.
func expectOldest(t *testing.T, ws *store.Store, want map[string]time.Duration) {
	t.Helper()
	got, err := ws.OldestOpenAsks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for kind, age := range want {
		if d := got[kind] - age; d < 0 || d > time.Minute {
			t.Errorf("%s age %s, want %s", kind, got[kind], age)
		}
	}
	if len(got) != len(want) {
		t.Errorf("ages %v, want the kinds of %v only", got, want)
	}
}
