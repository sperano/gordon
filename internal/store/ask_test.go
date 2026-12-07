package store_test

import (
	"reflect"
	"testing"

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
		if err := ws.RecordAskReply(ctx, e); err != nil {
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
