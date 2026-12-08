package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// askEntry adds a transcript entry of a task at minute past noon.
func askEntry(t *testing.T, dbURL string, vikunjaID int64, minute int, source store.TranscriptSource,
	kind store.TranscriptKind, detail, ref string) {
	t.Helper()
	at := time.Date(2026, 12, 7, 12, minute, 0, 0, time.UTC)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, detail, ref)
		VALUES ($1, $2, $3, $4, $5, $6)`, vikunjaID, at, string(source), string(kind), detail, ref)
}

// TestAskActivity: the web role reads a project's last ask and its
// Session's last reply from its tasks' transcripts; another project's,
// another Session's and the entries that are no ask are left out.
func TestAskActivity(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `UPDATE tasks SET project = 'vigie' WHERE vikunja_id = 106`)
	if got, err := web.AskActivity(ctx, "gordon", "ask-gordon"); err != nil || got.LastAsk != nil || got.LastReply != nil {
		t.Fatalf("AskActivity of a silent project = %+v, %v; want nothing", got, err)
	}
	gordon, owned := store.SourceGordon, store.KindOwnerMessage
	askEntry(t, dbURL, 101, 1, gordon, owned, "ask", "")
	askEntry(t, dbURL, 101, 2, gordon, store.KindAgentReply, "ask", "ask-gordon")
	askEntry(t, dbURL, 102, 3, gordon, owned, "ask", "")
	askEntry(t, dbURL, 102, 4, gordon, store.KindAgentReply, "ask interrupted", "ask-gordon")
	// None of these is the project's ask lane: a do message, a Vikunja
	// comment, an agent's other reply, another Session's, another project's.
	askEntry(t, dbURL, 103, 5, gordon, owned, "do", "message/9")
	askEntry(t, dbURL, 103, 6, store.SourceVikunja, owned, "ask", "")
	askEntry(t, dbURL, 103, 7, gordon, store.KindAgentReply, "asked", "ask-gordon")
	askEntry(t, dbURL, 103, 8, gordon, store.KindAgentReply, "ask", "ask-other")
	askEntry(t, dbURL, 106, 9, gordon, owned, "ask", "")
	askEntry(t, dbURL, 106, 10, gordon, store.KindAgentReply, "ask", "ask-gordon")

	at := func(minute int) time.Time { return time.Date(2026, 12, 7, 12, minute, 0, 0, time.UTC) }
	got, err := web.AskActivity(ctx, "gordon", "ask-gordon")
	if err != nil || got.LastAsk == nil || got.LastReply == nil {
		t.Fatalf("AskActivity = %+v, %v", got, err)
	}
	got.LastAsk.At, got.LastReply.At = got.LastAsk.At.UTC(), got.LastReply.At.UTC()
	want := store.AskActivity{LastAsk: &store.AskTurn{Task: gordonID(t, owner, 102), At: at(3), Detail: "ask"},
		LastReply: &store.AskTurn{Task: gordonID(t, owner, 102), At: at(4), Detail: "ask interrupted"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("AskActivity = %+v / %+v, want %+v / %+v", got.LastAsk, got.LastReply, want.LastAsk, want.LastReply)
	}

	// A completed reply newer than the interrupted one is the last.
	askEntry(t, dbURL, 101, 11, gordon, store.KindAgentReply, "ask", "ask-gordon")
	got, err = web.AskActivity(ctx, "gordon", "ask-gordon")
	if err != nil || got.LastReply == nil {
		t.Fatalf("AskActivity after a completed reply = %+v, %v", got, err)
	}
	got.LastReply.At = got.LastReply.At.UTC()
	if want := (store.AskTurn{Task: gordonID(t, owner, 101), At: at(11), Detail: "ask"}); *got.LastReply != want {
		t.Fatalf("LastReply = %+v, want %+v", *got.LastReply, want)
	}
}
