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
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'done' WHERE vikunja_id = $1`, int64(transcriptTask))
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
// unanswered; the last reply makes it wait on the owner. A failed ask,
// an ask on another task and an action of another kind do not hold it.
func TestAskReplyWaitsForOtherAsks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAskTask(t, dbURL)
	const value = "5/cmd"
	seedTaskAsk(t, dbURL, action.AskSession, "ask-a", value, store.ActionRunning, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-b", value, store.ActionPending, `{"task":5}`)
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
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Fatalf("status after the last reply %q, want waiting_on_you", got)
	}
}

// askRunning is the change an ask's attempt makes.
var askRunning = route.StatusChange{TaskID: transcriptTask, Status: route.StatusRunning,
	From: []string{route.StatusBacklog, route.StatusWaitingOnYou}}

// askWaiting is the change an ask's reply makes.
func askWaiting() *route.StatusChange {
	return &route.StatusChange{TaskID: transcriptTask, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusRunning}}
}

// askReply is an ask's reply on the transcript task, keyed key.
func askReply(key string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: "claude-opus", Detail: "ask", Ref: "ask-gordon", Body: "Because."}
}

// seedAskTask creates the transcript task, an ask task in the backlog.
func seedAskTask(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'gordon', 'T', 'backlog', 'ask')`, int64(transcriptTask))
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
