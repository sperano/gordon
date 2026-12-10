package store_test

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestTaskThreadReadsTheTasksMessages: a task's thread is its messages
// (owner messages, agent replies, notices, comments) from Vikunja and
// Gordon, the import's historical ones first by time, then the others in
// recording order; its pull requests' GitHub messages, its events and its
// commands are left out, and so are other tasks' messages.
func TestTaskThreadReadsTheTasksMessages(t *testing.T) {
	s, dbURL := storetest.Open(t)
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	insert := func(task int64, source store.TranscriptSource, kind store.TranscriptKind, key string, historical bool) {
		storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, body, key, historical)
			VALUES ($1, $2, $3, $4, 'a', $5, NULLIF($5, ''), $6)`, task, old, string(source), string(kind), key, historical)
	}
	insert(5, store.SourceGordon, store.KindNotice, "notice", false)
	insert(5, store.SourceVikunja, store.KindOwnerMessage, "vikunja/comment/1", false)
	insert(5, store.SourceGitHub, store.KindOwnerMessage, "github/1", false)
	insert(5, store.SourceGordon, store.KindRunEvent, "run", false)
	insert(5, store.SourceGordon, store.KindCommand, "command", false)
	insert(5, store.SourceGordon, store.KindAgentReply, "reply", false)
	insert(5, store.SourceVikunja, store.KindComment, "vikunja/comment/0", true)
	insert(5, store.SourceVikunja, store.KindTaskCreated, "created", false)
	insert(6, store.SourceGordon, store.KindNotice, "elsewhere", false)
	rs, err := s.TaskThread(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range rs {
		keys = append(keys, r.Key)
	}
	want := []string{"vikunja/comment/0", "notice", "vikunja/comment/1", "reply"}
	if len(keys) != len(want) {
		t.Fatalf("thread keys %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("thread keys %v, want %v", keys, want)
		}
	}
	if r := rs[1]; r.Source != store.SourceGordon || r.Kind != store.KindNotice || r.Author != "a" || r.Body != "notice" ||
		!r.At.Equal(old) {
		t.Fatalf("notice record %+v", r)
	}
}

// TestTaskThreadAsTheWorker: the worker reads a thread and records on
// it, an entry of a recorded key adding nothing.
func TestTaskThreadAsTheWorker(t *testing.T) {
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
	e := store.TranscriptEntry{TaskID: 5, Key: "post-notice:vikunja/task/5:start:x", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: "gordon", Detail: "start", Body: "<p>STARTED</p>"}
	for range 2 {
		if err := ws.RecordKeyedEntry(ctx, e); err != nil {
			t.Fatalf("worker RecordKeyedEntry: %v", err)
		}
	}
	rs, err := ws.TaskThread(ctx, 5)
	if err != nil || len(rs) != 1 || rs[0].Key != e.Key || rs[0].Detail != "start" || rs[0].Body != e.Body {
		t.Fatalf("worker TaskThread = %+v, %v; want the one notice", rs, err)
	}
	if ok, err := ws.TranscriptKeyRecorded(ctx, e.Key); err != nil || !ok {
		t.Fatalf("worker TranscriptKeyRecorded = %v, %v", ok, err)
	}
}
