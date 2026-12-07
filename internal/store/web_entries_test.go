package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// TestWebRoleReadsEntriesByKeyAndTask: the web role finds the entries
// recorded under a command's keys, in recording order, and the task
// whose thread holds an entry.
func TestWebRoleReadsEntriesByKeyAndTask(t *testing.T) {
	owner, web, _ := webStore(t)
	const command = "command/task/101/web-k"
	for _, e := range []store.TranscriptEntry{
		{TaskID: 101, Key: command, Source: store.SourceGordon, Kind: store.KindCommand, Detail: "set-relation blocked_by 102"},
		{TaskID: 102, Key: "command/task/102/web-k", Source: store.SourceGordon, Kind: store.KindCommand, Detail: "close"},
		{TaskID: 101, Key: command + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Detail: "refused relation-cycle"},
	} {
		if err := owner.RecordKeyedEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := web.EntriesByKey(ctx, []string{command + "/refused", command, "command/task/101/web-none"})
	if err != nil || len(got) != 2 || got[0].Key != command || got[1].Key != command+"/refused" ||
		got[1].Detail != "refused relation-cycle" || got[0].ID >= got[1].ID {
		t.Fatalf("entries %+v (%v), want the command then its refusal", got, err)
	}
	if none, err := web.EntriesByKey(ctx, []string{"command/task/101/web-none"}); err != nil || len(none) != 0 {
		t.Fatalf("no such key: %+v (%v)", none, err)
	}
	if task, err := web.EntryTask(ctx, got[1].ID); err != nil || task != 101 {
		t.Fatalf("entry task %d (%v), want 101", task, err)
	}
	if _, err := web.EntryTask(ctx, got[1].ID+1000); !errors.Is(err, store.ErrNoEntry) {
		t.Fatalf("unknown entry: %v, want ErrNoEntry", err)
	}
}
