package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestRecordAskReply: the worker role records an ask's reply once, its
// key a resend finds, its NUL characters dropped.
func TestRecordAskReply(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	const key = "ask/ask-gordon/5/k1"
	if ok, err := ws.TranscriptKeyRecorded(ctx, key); ok || err != nil {
		t.Fatalf("recorded before = %v, %v", ok, err)
	}
	e := store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceGordon, Kind: store.KindAgentReply,
		Author: "claude-opus", Detail: "ask", Ref: "ask-gordon", Body: "Because\x00."}
	for range 2 {
		if err := ws.RecordAskReply(ctx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	want := []entry{{Task: transcriptTask, Source: "gordon", Kind: "agent_reply", Author: "claude-opus", Detail: "ask",
		Ref: "ask-gordon", Body: "Because."}}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %+v, want %+v", got, want)
	}
	if ok, err := ws.TranscriptKeyRecorded(ctx, key); !ok || err != nil {
		t.Fatalf("recorded after = %v, %v", ok, err)
	}
}

// TestAskTaskStatus: the worker role makes an ask task running, its
// reply recorded with the change to waiting on the owner; a reply
// recorded again changes no status, and a reply to a task moved on since
// (closed) leaves it where it is.
func TestAskTaskStatus(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAskTask(t, dbURL)
	if err := ws.ChangeTaskStatus(ctx, askRunning); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the ask %q, want running", got)
	}
	e := askReply("ask/ask-gordon/5/k1")
	if err := ws.RecordAskReply(ctx, e, askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Fatalf("status after the reply %q, want waiting_on_you", got)
	}
	if err := ws.ChangeTaskStatus(ctx, askRunning); err != nil {
		t.Fatal(err)
	}
	if err := ws.RecordAskReply(ctx, e, askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the reply recorded again %q, want running", got)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE id = $1`, int64(transcriptTask))
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-gordon/5/k2"), askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusDone {
		t.Fatalf("status after a reply to a closed task %q, want done", got)
	}
	if got := entries(t, dbURL); len(got) != 2 || got[0].Body != "Because." || got[1].Body != "Because." {
		t.Fatalf("entries %+v, want the two replies", got)
	}
}

// TestAskReplyWaitsForOtherAsks: a reply leaves an ask task running
// while another ask on it (a fan-out's second Session) is unfinished and
// unanswered (pending, running or ambiguous); the last reply makes it
// wait on the owner. A failed ask, an ask on another task and an action
// of another kind do not hold it.
func TestAskReplyWaitsForOtherAsks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAskTask(t, dbURL)
	const value = "5/cmd"
	seedTaskAsk(t, dbURL, action.AskSession, "ask-a", value, store.ActionRunning, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-b", value, store.ActionPending, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-unsure", value, store.ActionAmbiguous, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-dead", value, store.ActionFailed, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-other", "6/cmd", store.ActionRunning, `{"task":6}`)
	seedTaskAsk(t, dbURL, action.React, "ask-c", value, store.ActionPending, `not json`)
	if err := ws.ChangeTaskStatus(ctx, askRunning); err != nil {
		t.Fatal(err)
	}
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-a/"+value), askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the first reply %q, want running", got)
	}
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-b/"+value), askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status with an ambiguous ask unanswered %q, want running", got)
	}
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-unsure/"+value), askWaiting()); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Fatalf("status after the last reply %q, want waiting_on_you", got)
	}
}

// TestFailedAskSettlesTask: a dead-lettered ask leaves its running ask
// task waiting on the owner once no other ask on it is unanswered (an
// earlier ask's reply recorded); while another is, it stays running.
func TestFailedAskSettlesTask(t *testing.T) {
	for _, tc := range []struct {
		name string
		// replied records the other ask's reply before the failure.
		replied bool
		want    store.TaskStatus
	}{
		{name: "other ask answered", replied: true, want: store.StatusWaitingOnYou},
		{name: "other ask unanswered", want: store.StatusRunning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, _ := failedAskTask(t, "ask")
			if tc.replied {
				if err := ws.RecordAskReply(ctx, askReply("ask/ask-a/5/cmd"), askWaiting()); err != nil {
					t.Fatal(err)
				}
			}
			failClaimedAsk(t, ws)
			if got := statusOf(t, ws); got != tc.want {
				t.Fatalf("status after the failure %q, want %q", got, tc.want)
			}
		})
	}
}

// TestFailedAskLeavesOtherTasks: a dead-lettered ask, the last under way,
// leaves alone a task in another mode and an ask task no longer running.
func TestFailedAskLeavesOtherTasks(t *testing.T) {
	for _, tc := range []struct {
		name, mode, status string
	}{
		{name: "do task", mode: "do", status: "running"},
		{name: "closed ask task", mode: "ask", status: "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, dbURL := failedAskTask(t, tc.mode)
			storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, int64(transcriptTask), tc.status)
			if err := ws.RecordAskReply(ctx, askReply("ask/ask-a/5/cmd"), nil); err != nil {
				t.Fatal(err)
			}
			failClaimedAsk(t, ws)
			if got := statusOf(t, ws); got != store.TaskStatus(tc.status) {
				t.Fatalf("status after the failure %q, want %q", got, tc.status)
			}
		})
	}
}

// TestFailedNonAskActionLeavesAskTask: a dead-lettered action of another
// kind whose value starts with the ask task's id leaves the running ask
// task alone, though no ask on it is unanswered.
func TestFailedNonAskActionLeavesAskTask(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'T', 'running', 'ask')`, int64(transcriptTask))
	seedTaskAsk(t, dbURL, action.AskSession, "ask-a", "5/cmd", store.ActionRunning, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.React, "react-a", "5/cmd", store.ActionPending, `{}`)
	if err := ws.RecordAskReply(ctx, askReply("ask/ask-a/5/cmd"), nil); err != nil {
		t.Fatal(err)
	}
	c := claimAction(t, ws, "w")
	if action.Kind(c.Action.Kind) != action.React {
		t.Fatalf("claimed kind %q, want %q", c.Action.Kind, action.React)
	}
	if err := ws.ActionFailed(ctx, c.Lease, "react failed"); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the failure %q, want running", got)
	}
}

// failedAskTask seeds the transcript task in mode, running, with two
// asks: ask-a running, ask-b pending (the one failClaimedAsk fails).
func failedAskTask(t *testing.T, mode string) (*store.Store, string) {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'T', 'running', $2)`, int64(transcriptTask), mode)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-a", "5/cmd", store.ActionRunning, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-b", "5/cmd", store.ActionPending, `{"task":5}`)
	return ws, dbURL
}

// failClaimedAsk claims the pending ask and dead-letters it.
func failClaimedAsk(t *testing.T, ws *store.Store) {
	t.Helper()
	c := claimAction(t, ws, "w")
	if c.Action.Target != "kelos-session/kelos-agents/ask-b" {
		t.Fatalf("claimed %q, want ask-b", c.Action.Target)
	}
	if err := ws.ActionFailed(ctx, c.Lease, "session failed"); err != nil {
		t.Fatal(err)
	}
}

// askRunning is the change an ask's attempt makes.
var askRunning = route.StatusChange{TaskID: transcriptTask, Status: route.StatusRunning,
	From: []string{route.StatusBacklog, route.StatusWaitingOnYou}}

// askWaiting is the change an ask's reply makes.
func askWaiting() *store.AskAnswer {
	return &store.AskAnswer{Change: &route.StatusChange{TaskID: transcriptTask, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusRunning}}}
}

// askReply is an ask's reply on the transcript task, keyed key.
func askReply(key string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: "claude-opus", Detail: "ask", Ref: "ask-gordon", Body: "Because."}
}

// seedAskTask creates the transcript task, an ask task in the backlog.
func seedAskTask(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'T', 'backlog', 'ask')`, int64(transcriptTask))
}

// seedTaskAsk queues an action of kind on Session session with value
// and detail, in state.
func seedTaskAsk(t *testing.T, dbURL string, kind action.Kind, session, value, state, detail string) {
	t.Helper()
	target := "kelos-session/kelos-agents/" + session
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('command', $1, 'command', 'vikunja/project/3', '{}', '{}') RETURNING id`,
		[]any{"seed/" + string(kind) + "/" + target + "/" + value}, &inbox)
	a := action.New(kind, action.Target(target), value)
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, value, detail, family, state)
		VALUES ($1, $2, $3, $4, $5, $6, 'task-command', $7)`,
		inbox, a.Key, string(a.Kind), string(a.Target), a.Value, detail, state)
}
