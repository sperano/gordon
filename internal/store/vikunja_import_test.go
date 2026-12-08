package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// importBase is the time the imported tasks of these tests were created.
var importBase = time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)

const (
	importParent  = 201
	importChild   = 202
	importProject = 9
)

func importEntry(key, body string, at time.Duration) store.ImportedEntry {
	return store.ImportedEntry{At: importBase.Add(at), TranscriptEntry: store.TranscriptEntry{Key: key,
		Source: store.SourceVikunja, Kind: store.KindOwnerMessage, Author: "eric", Body: body}}
}

// imported is task id as the import writes it: created at importBase, a
// creation entry and one comment, a parent relation from the child.
func imported(id int64, comment string) store.ImportedTask {
	created := importEntry("vikunja/task.created/"+decimal(id), "<p>desc</p>", 0)
	created.KeepBody, created.Kind = true, store.KindTaskCreated
	return store.ImportedTask{Row: taskRow(id, store.StatusBacklog), ProjectID: importProject,
		Description: "<p>desc</p>", CreatedAt: importBase, Snapshot: json.RawMessage(`{"id":1}`),
		Relations: []store.TaskRelation{{Task: importChild, Kind: store.RelationParent, Other: importParent}},
		Entries: []store.ImportedEntry{created,
			importEntry("vikunja/comment/"+decimal(id*10), comment, time.Hour)}}
}

// decimal is n in base 10.
func decimal(n int64) string { return strconv.FormatInt(n, 10) }

func importOrFail(t *testing.T, s *store.Store, it store.ImportedTask) store.ImportResult {
	t.Helper()
	res, err := s.ImportTask(ctx, it)
	if err != nil {
		t.Fatalf("ImportTask %d: %v", it.Row.VikunjaID, err)
	}
	return res
}

// TestImportTaskIsIdempotent: a second import of the same task changes
// nothing, a comment edited since gets its new body, the creation entry
// keeps its own, and the relation is written without a subtask event.
func TestImportTaskIsIdempotent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	res := importOrFail(t, s, imported(importChild, "<p>b</p>"))
	if !res.NewTask || res.EntriesAdded != 2 || res.EntriesUpdated != 0 {
		t.Fatalf("first import %+v", res)
	}
	again := importOrFail(t, s, imported(importChild, "<p>b</p>"))
	if again.NewTask || again.EntriesAdded != 0 || again.EntriesUpdated != 0 || again.ID != res.ID {
		t.Fatalf("second import %+v, want nothing changed on task %d", again, res.ID)
	}
	edited := imported(importChild, "<p>b, edited</p>")
	edited.Entries[0].Body = "<p>new description</p>"
	if r := importOrFail(t, s, edited); r.EntriesUpdated != 1 || r.EntriesAdded != 0 {
		t.Fatalf("edited import %+v, want the comment updated", r)
	}
	st, err := s.ImportStateOf(ctx, importChild)
	if err != nil || !st.Exists || !st.Imported || st.ID != res.ID || !st.CreatedAt.Equal(importBase) ||
		st.Description == nil || *st.Description != "<p>desc</p>" {
		t.Fatalf("state %+v, %v", st, err)
	}
	want := map[string]string{"vikunja/task.created/202": "<p>desc</p>", "vikunja/comment/2020": "<p>b, edited</p>"}
	if !reflect.DeepEqual(st.Bodies, want) {
		t.Fatalf("bodies %v, want %v", st.Bodies, want)
	}
	if rels := relations(t, dbURL); len(rels) != 1 || rels[0].Task != importChild {
		t.Fatalf("relations %+v", rels)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'subtask_event'`); n != 0 {
		t.Fatalf("%d subtask events, want none for an imported relation", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM vikunja_imports`); n != 2 {
		t.Fatalf("%d import records, want 2", n)
	}
	if id, err := s.VikunjaTaskID(ctx, importChild); err != nil || id != res.ID {
		t.Fatalf("VikunjaTaskID = %d, %v; want %d", id, err, res.ID)
	}
	if _, err := s.VikunjaTaskID(ctx, 999); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("VikunjaTaskID of an unknown task: %v", err)
	}
}

// TestImportKeepsTheLiveSyncsEntries: a comment the live path recorded
// is not duplicated; one imported before it reads first.
func TestImportKeepsTheLiveSyncsEntries(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, body, key)
		VALUES ($1, $2, 'vikunja', 'owner_message', 'eric', '<p>live</p>', 'vikunja/comment/2010')`,
		importParent, importBase.Add(2*time.Hour))
	it := imported(importParent, "<p>live</p>")
	it.Entries = append(it.Entries, importEntry("vikunja/comment/2011", "<p>later</p>", 3*time.Hour))
	it.Entries[1].Key = "vikunja/comment/2010"
	it.Entries[1].At = importBase.Add(2 * time.Hour)
	if r := importOrFail(t, s, it); r.NewTask || r.EntriesAdded != 2 || r.EntriesUpdated != 0 {
		t.Fatalf("import %+v, want the creation and the later comment added", r)
	}
	var historical []bool
	for _, key := range []string{"vikunja/task.created/201", "vikunja/comment/2011"} {
		var h bool
		storetest.QueryRow(t, dbURL, `SELECT historical FROM transcript_entries WHERE key = $1`, []any{key}, &h)
		historical = append(historical, h)
	}
	if !reflect.DeepEqual(historical, []bool{true, false}) {
		t.Fatalf("historical %v, want the creation before the live comment only", historical)
	}
	id, _, err := s.TaskByVikunjaID(ctx, importParent)
	if err != nil {
		t.Fatal(err)
	}
	_, recs, err := s.TaskTranscript(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, r := range recs {
		bodies = append(bodies, r.Body)
	}
	if !reflect.DeepEqual(bodies, []string{"<p>desc</p>", "<p>live</p>", "<p>later</p>"}) {
		t.Fatalf("transcript %v", bodies)
	}
	if _, rest, err := s.TaskTranscript(ctx, id, recs[0].ID, 10); err != nil || len(rest) != 2 || rest[0].Body != "<p>live</p>" {
		t.Fatalf("after the historical entry: %+v, %v", rest, err)
	}
	rt, err := s.RecentTranscript(ctx, importParent, nil, 1)
	if err != nil || len(rt.Entries) != 1 || rt.Entries[0].Body != "<p>later</p>" || !rt.Earlier {
		t.Fatalf("recent %+v, %v; want the newest comment", rt, err)
	}
}

// TestImportArchivesAClosedTask: an archived task is closed, left out of
// the open tasks and refused by the ledger; the sync reopens it.
func TestImportArchivesAClosedTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	it := imported(importParent, "<p>a</p>")
	it.Archived, it.Close, it.Row.Status = true, store.StatusWontDo, store.StatusWontDo
	importOrFail(t, s, it)
	var first time.Time
	storetest.QueryRow(t, dbURL, `SELECT archived_at FROM tasks WHERE vikunja_id = $1`, []any{int64(importParent)}, &first)
	importOrFail(t, s, it)
	var again time.Time
	var status string
	storetest.QueryRow(t, dbURL, `SELECT archived_at, status FROM tasks WHERE vikunja_id = $1`,
		[]any{int64(importParent)}, &again, &status)
	if !again.Equal(first) || status != string(store.StatusWontDo) {
		t.Fatalf("archived at %v then %v, status %s", first, again, status)
	}
	id, err := s.VikunjaTaskID(ctx, importParent)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.TaskView(ctx, id); err != nil || !v.Archived || v.Description == nil || *v.Description != "<p>desc</p>" {
		t.Fatalf("TaskView = %+v, %v; want archived with its description", v, err)
	}
	if !s.Ledger(ctx).TaskArchived(importParent) || s.Ledger(ctx).TaskArchived(importChild) {
		t.Fatal("ledger: want only the archived task archived")
	}
	open := taskRow(importChild, store.StatusBacklog)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{open}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OpenTasks(ctx); err != nil || !reflect.DeepEqual(got, []int64{importChild}) {
		t.Fatalf("OpenTasks = %v, %v; want the archived task left out", got, err)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if s.Ledger(ctx).TaskArchived(importParent) {
		t.Fatal("a task the sync lists open again is still archived")
	}
}

// TestPassLockHoldsOffTheTaskSync: while the import holds the pass lock,
// a task sync pass is skipped; after it, the pass runs.
func TestPassLockHoldsOffTheTaskSync(t *testing.T) {
	s, _ := storetest.Open(t)
	lock, err := s.TaskSyncPassLock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close(ctx)
	err = lock.Hold(ctx, func(c context.Context) error {
		if ran, err := s.WithTaskSyncPass(c, func(context.Context) error { return nil }); ran || err != nil {
			t.Errorf("pass under the import's lock ran = %v, %v; want skipped", ran, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := s.WithTaskSyncPass(ctx, func(context.Context) error { return nil }); !ran || err != nil {
		t.Fatalf("pass after the lock was released ran = %v, %v", ran, err)
	}
}
