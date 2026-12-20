package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// draftStores are a worker and a web store on one database.
func draftStores(t *testing.T) (worker, web *store.Store) {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	wr, wb := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: wr, Web: wb}); err != nil {
		t.Fatal(err)
	}
	var err error
	if worker, err = store.Open(ctx, storetest.WithUser(t, dbURL, wr, rolePassword)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Close)
	if web, err = store.Open(ctx, storetest.WithUser(t, dbURL, wb, rolePassword)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(web.Close)
	return worker, web
}

// draftBodies are the web role's drafts of task, as key=body.
func draftBodies(t *testing.T, web *store.Store, task int64) []string {
	t.Helper()
	ds, err := web.AskDrafts(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, d := range ds {
		if d.TaskID != task || d.Author != "claude-opus" || d.At.IsZero() {
			t.Errorf("draft %+v: task, author or time wrong", d)
		}
		out = append(out, d.Key+"="+d.Body)
	}
	return out
}

func askDraft(key, body string) store.AskDraft {
	return store.AskDraft{TaskID: transcriptTask, Key: key, Author: "claude-opus", Body: body}
}

// TestAskDrafts: the worker role replaces a key's draft (NUL characters
// dropped), the web role reads a task's drafts by key, and the reply's
// record deletes its draft and refuses a later one.
func TestAskDrafts(t *testing.T) {
	ws, web := draftStores(t)
	const k1, k2 = "ask/ask-gordon/5/k1", "ask/ask-gordon-gpt/5/k1"
	for _, d := range []store.AskDraft{askDraft(k1, "Fir"), askDraft(k2, "Other"), askDraft(k1, "First\x00.")} {
		if err := ws.SaveAskDraft(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	other := askDraft("ask/ask-gordon/6/k1", "Elsewhere")
	other.TaskID = transcriptTask + 1
	if err := ws.SaveAskDraft(ctx, other); err != nil {
		t.Fatal(err)
	}
	if got, want := draftBodies(t, web, transcriptTask), []string{k2 + "=Other", k1 + "=First."}; !slices.Equal(got, want) {
		t.Fatalf("drafts %q, want %q", got, want)
	}
	if err := ws.RecordAskReply(ctx, askReply(k1), nil); err != nil {
		t.Fatal(err)
	}
	if err := ws.SaveAskDraft(ctx, askDraft(k1, "Late")); err != nil {
		t.Fatal(err)
	}
	if got, want := draftBodies(t, web, transcriptTask), []string{k2 + "=Other"}; !slices.Equal(got, want) {
		t.Fatalf("drafts after the reply %q, want %q", got, want)
	}
}
