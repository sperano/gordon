package store_test

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// mirrorFixedAt is the time of an entry recorded with an explicit
// timestamp, which its mirrored row must keep rather than restamp.
const mirrorFixedAt = "2026-01-02T03:04:05Z"

// oldChatEntry is a global_chat_entries row read back.
type oldChatEntry struct{ Role, Author, Body, Key string }

// oldChatEntries reads global_chat_entries, in id order.
func oldChatEntries(t *testing.T, dbURL string) []oldChatEntry {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT role, author, body, key FROM global_chat_entries ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[oldChatEntry])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGlobalChatEntryMirror: an owner message or reply the worker
// records in the global chat task's transcript under a chat's key gets a
// global_chat_entries row too, once (the copy back finds its key taken),
// at the entry's own time, so an older pod's recovery and reads see it;
// notices, empty bodies, other keys and other tasks' entries do not, and
// an older pod's write under a mirrored key changes nothing.
func TestGlobalChatEntryMirror(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	workerRole := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: workerRole, Web: role(t, dbURL)}); err != nil {
		t.Fatal(err)
	}
	worker, err := store.Open(ctx, storetest.WithUser(t, dbURL, workerRole, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	_, key, err := owner.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.TranscriptEntry{
		{TaskID: key, Kind: store.KindOwnerMessage, Author: "eric", Body: "hi", Key: "global-chat/a/owner"},
		{TaskID: key, Kind: store.KindAgentReply, Author: "claude-opus", Body: "hello", Key: "global-chat/a/assistant"},
		{TaskID: key, Kind: store.KindNotice, Author: "gordon", Body: "held", Key: "global-chat/a/held"},
		{TaskID: key, Kind: store.KindAgentReply, Author: "claude-opus", Body: "on the task", Key: "ask/s/1000004/x"},
		{TaskID: 77, Kind: store.KindOwnerMessage, Author: "eric", Body: "elsewhere", Key: "global-chat/b/owner"},
		{TaskID: key, Kind: store.KindOwnerMessage, Author: "eric", Body: "", Key: "global-chat/e/owner"},
	} {
		e.Source, e.Detail = store.SourceGordon, "ask"
		if err := worker.RecordKeyedEntry(ctx, e); err != nil {
			t.Fatalf("recording %s: %v", e.Key, err)
		}
	}
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, detail, body, key)
		VALUES ($1, $2, 'gordon', 'owner_message', 'eric', 'ask', 'then', 'global-chat/c/owner')`, key, mirrorFixedAt)
	want := []oldChatEntry{{Role: "owner", Author: "eric", Body: "hi", Key: "global-chat/a/owner"},
		{Role: "assistant", Author: "claude-opus", Body: "hello", Key: "global-chat/a/assistant"},
		{Role: "owner", Author: "eric", Body: "then", Key: "global-chat/c/owner"}}
	if got := oldChatEntries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("mirrored entries %+v\nwant %+v", got, want)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM global_chat_entries WHERE key = 'global-chat/c/owner'
		AND at = $1`, mirrorFixedAt); n != 1 {
		t.Fatalf("%d mirrored rows of chat c at %s, want 1", n, mirrorFixedAt)
	}
	// An older pod recording the same reply (RecordGlobalChatEntry).
	storetest.Exec(t, dbURL, `INSERT INTO global_chat_entries (role, author, body, key)
		VALUES ('assistant', 'claude-opus', 'again', 'global-chat/a/assistant') ON CONFLICT (key) DO NOTHING`)
	if got := oldChatEntries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries after an older pod's write %+v\nwant %+v", got, want)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE key LIKE 'global-chat/a/%'`); n != 3 {
		t.Fatalf("%d transcript entries of chat a, want each of the 3 once", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE key = 'global-chat/a/assistant'
		AND body = 'hello'`); n != 1 {
		t.Fatalf("chat a's reply: %d entries as first recorded, want 1", n)
	}
}
