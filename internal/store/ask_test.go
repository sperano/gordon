package store_test

import (
	"reflect"
	"testing"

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
// recorded again changes no status, so a task moved on since stays.
func TestAskTaskStatus(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'gordon', 'T', 'backlog', 'ask')`, int64(transcriptTask))
	running := route.StatusChange{TaskID: transcriptTask, Status: route.StatusRunning,
		From: []string{route.StatusBacklog, route.StatusWaitingOnYou}}
	if err := ws.ChangeTaskStatus(ctx, running); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the ask %q, want running", got)
	}
	e := store.TranscriptEntry{TaskID: transcriptTask, Key: "ask/ask-gordon/5/k1", Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: "claude-opus", Detail: "ask", Ref: "ask-gordon", Body: "Because."}
	waiting := &route.StatusChange{TaskID: transcriptTask, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusRunning}}
	if err := ws.RecordAskReply(ctx, e, waiting); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusWaitingOnYou {
		t.Fatalf("status after the reply %q, want waiting_on_you", got)
	}
	if err := ws.ChangeTaskStatus(ctx, running); err != nil {
		t.Fatal(err)
	}
	if err := ws.RecordAskReply(ctx, e, waiting); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, ws); got != store.StatusRunning {
		t.Fatalf("status after the reply recorded again %q, want running", got)
	}
	if got := entries(t, dbURL); len(got) != 1 || got[0].Body != "Because." {
		t.Fatalf("entries %+v, want the one reply", got)
	}
}
