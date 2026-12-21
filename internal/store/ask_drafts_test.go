package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/action"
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

// TestFailedAskDeletesItsDraft: dead-lettering an ask, a tasked chat or
// a chat on no task deletes the draft under its reply's key, and leaves
// another ask's draft; a failed action of another kind deletes none.
func TestFailedAskDeletesItsDraft(t *testing.T) {
	const value = "5/cmd"
	const kept = "ask/ask-a/" + value
	const tasked = `{"task":5}`
	for _, tc := range []struct {
		name string
		kind action.Kind
		// key is the draft the claimed action's failure finds.
		key string
		// detail is the action's (a chat on no task names no task).
		detail string
		want   []string
	}{
		{name: "ask", kind: action.AskSession, key: "ask/ask-b/" + value, detail: tasked,
			want: []string{kept + "=Other"}},
		{name: "tasked chat", kind: action.ChatSession, key: "ask/ask-b/" + value, detail: tasked,
			want: []string{kept + "=Other"}},
		{name: "chat on no task", kind: action.ChatSession, key: "global-chat/" + value + "/assistant",
			detail: `{"text":"hi","variant":"claude-opus"}`, want: []string{kept + "=Other"}},
		{name: "another kind", kind: action.React, key: "ask/ask-b/" + value, detail: tasked,
			want: []string{kept + "=Other", "ask/ask-b/" + value + "=Partial"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, dbURL := storetest.Open(t)
			ws := workerStore(t, owner, dbURL)
			seedTaskAsk(t, dbURL, tc.kind, "ask-b", value, store.ActionPending, tc.detail)
			for _, d := range []store.AskDraft{askDraft(kept, "Other"), askDraft(tc.key, "Partial")} {
				if err := ws.SaveAskDraft(ctx, d); err != nil {
					t.Fatal(err)
				}
			}
			c := claimAction(t, ws, "w")
			if err := ws.ActionFailed(ctx, c.Lease, "session failed"); err != nil {
				t.Fatal(err)
			}
			if got := draftBodies(t, ws, transcriptTask); !slices.Equal(got, tc.want) {
				t.Fatalf("drafts %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAskDraftWaitsForTheReply: a draft write while the reply's record
// holds the transcript lock, its entry not yet committed, waits for it
// and then writes nothing, instead of reading the transcript before the
// commit and bringing the draft back.
func TestAskDraftWaitsForTheReply(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	const key = "ask/ask-gordon/5/k1"
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx) //nolint:errcheck // the test's own connection
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, int64(transcriptTask)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, ref, body, key)
		VALUES ($1, 'gordon', 'agent_reply', 'claude-opus', 'ask', 'ask-gordon', 'Done.', $2)`,
		int64(transcriptTask), key); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- ws.SaveAskDraft(ctx, askDraft(key, "Partial")) }()
	waitForAdvisoryWaiter(t, tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := draftBodies(t, ws, transcriptTask); len(got) != 0 {
		t.Fatalf("drafts after the reply %q, want none", got)
	}
}

// TestAskDraftRefusesNoTask: a draft names a task, as every task-key
// table does: a Gordon id of zero or below is refused.
func TestAskDraftRefusesNoTask(t *testing.T) {
	worker, _ := draftStores(t)
	for _, task := range []int64{0, -1} {
		d := askDraft("ask/ask-gordon/5/k1", "Partial")
		d.TaskID = task
		var pgErr *pgconn.PgError
		if err := worker.SaveAskDraft(ctx, d); !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation ||
			pgErr.ConstraintName != "ask_drafts_task_key_check" {
			t.Errorf("task key %d: %v, want the task_key check's refusal", task, err)
		}
	}
}
