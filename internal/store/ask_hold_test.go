package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLastKeyedEntry: the worker reads the latest entry of a task whose
// key starts with the prefix, by insertion order; another task's entry,
// a key that only shares the prefix's start and a prefix with LIKE
// wildcards in it match nothing else; no match is the zero entry.
func TestLastKeyedEntry(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	prefix := store.AskHoldKey("session-x", "2450/k_1")
	if prefix != "ask-held/session-x/2450/k_1/" {
		t.Fatalf("prefix %q", prefix)
	}
	got, err := ws.LastKeyedEntry(ctx, 2450, prefix)
	if err != nil || got != (store.TranscriptEntry{}) {
		t.Fatalf("no entry: %+v, %v; want the zero entry", got, err)
	}
	for _, e := range []store.TranscriptEntry{
		{TaskID: 2450, Key: prefix + "1", Body: "first"},
		{TaskID: 2450, Key: prefix + "2", Body: "second"},
		{TaskID: 2451, Key: prefix + "3", Body: "other task"},
		{TaskID: 2450, Key: "ask-held/session-x/2450/k_10/1", Body: "longer value"},
		{TaskID: 2450, Key: "ask-held/session-x/2450/kx1/1", Body: "wildcard match"},
	} {
		e.Source, e.Kind = store.SourceGordon, store.KindNotice
		if err := ws.RecordKeyedEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err = ws.LastKeyedEntry(ctx, 2450, prefix)
	want := store.TranscriptEntry{TaskID: 2450, Key: prefix + "2", Body: "second"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("last %+v, %v; want %+v", got, err, want)
	}
}
