package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestTranscriptRecordsCarryTheirKey: an entry is read back with the key
// that deduplicates it (the web app matches it to the command it sent);
// one recorded without a key reads as none.
func TestTranscriptRecordsCarryTheirKey(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	gordonID, _, err := s.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	const key = "command/task/5/web-k"
	msg := store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceGordon, Kind: store.KindOwnerMessage,
		Author: "eric", Detail: "do", Ref: "message/42", Body: "go"}
	refused := store.TranscriptEntry{TaskID: transcriptTask, Key: key + "/refused", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: "gordon", Detail: "refused task-done", Body: "do was refused: task-done"}
	completeWith(t, s, "k1", route.Decision{Outcome: route.Ignore}, store.Transcript{Entries: []store.TranscriptEntry{msg, refused}})
	if last, err := s.LastMessages(ctx, []int64{gordonID}); err != nil || len(last) != 1 || last[0].Entry.Key != key {
		t.Fatalf("LastMessages = %+v, %v; want the message with its key", last, err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, body) VALUES ($1, 'vikunja', 'comment', 'x')`,
		transcriptTask)
	_, recs, err := s.TaskTranscript(ctx, gordonID, 0, 10)
	if err != nil || len(recs) != 3 {
		t.Fatalf("TaskTranscript = %+v, %v; want three records", recs, err)
	}
	if recs[0].Key != key || recs[0].Ref != "message/42" || recs[1].Key != key+"/refused" || recs[1].Kind != store.KindNotice ||
		recs[2].Key != "" {
		t.Fatalf("records %+v", recs)
	}
}
