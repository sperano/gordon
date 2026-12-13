package store_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/route"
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

// TestImportStateLeavesOutRelationsToGordonTasks: a relation between an
// imported task and one created in Gordon, which has no Vikunja id, is
// not read as the import's, and a later import of the task keeps it.
func TestImportStateLeavesOutRelationsToGordonTasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	child := importOrFail(t, s, imported(importChild, "<p>b</p>"))
	var native int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'T', 'backlog', 'do')
		RETURNING id`, nil, &native)
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, $3, $2), ($2, $3, $1)`,
		native, child.ID, string(store.RelationParent))
	want := []store.TaskRelation{{Task: importChild, Kind: store.RelationParent, Other: importParent}}
	st, err := s.ImportStateOf(ctx, importChild)
	if err != nil || !reflect.DeepEqual(st.Relations, want) {
		t.Fatalf("relations %+v, %v; want %+v", st.Relations, err, want)
	}
	importOrFail(t, s, imported(importChild, "<p>b</p>"))
	if n := count(t, dbURL, `SELECT count(*) FROM task_relations WHERE $1 IN (task_id, other_id)`, native); n != 2 {
		t.Fatalf("%d relations to the Gordon task after an import, want 2", n)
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
	id, _, err := s.TaskByKey(ctx, importParent)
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

// The v2 versions of the pull request files' migration and of the
// import's, which follows it.
const (
	pullRequestFilesVersion = 12
	vikunjaImportVersion    = 13
)

// TestVikunjaImportMigrationFollowsPullRequestFiles: the import's
// migration is v2 0013, after 0012_pull_request_files; a database at 0012
// applies it and the rest of the v2 track, keeps its rows (a task not archived, an entry not
// historical, a pull request's files), and the import then runs on it.
func TestVikunjaImportMigrationFollowsPullRequestFiles(t *testing.T) {
	names := store.MigrationNamesV2()
	if len(names) < vikunjaImportVersion || names[pullRequestFilesVersion-1] != "0012_pull_request_files.sql" ||
		names[vikunjaImportVersion-1] != "0013_vikunja_import.sql" {
		t.Fatalf("v2 migrations %v, want 0012_pull_request_files then 0013_vikunja_import", names)
	}
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, pullRequestFilesVersion); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'gordon', 'T', 'backlog', 'do')`, int64(importParent))
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, body, key)
		VALUES ($1, 'vikunja', 'owner_message', 'eric', '<p>live</p>', 'vikunja/comment/1')`, int64(importParent))
	storetest.Exec(t, dbURL, `INSERT INTO pull_request_files (repository, number, vikunja_id, files)
		VALUES ('sperano/gordon', 7, $1, '{a.go}')`, int64(importParent))
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-pullRequestFilesVersion || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0012", n, err, latest.V2-pullRequestFilesVersion)
	}
	if v, err := s.SchemaVersions(ctx); v != latest || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, latest)
	}
	var archived, historical bool
	var files int
	storetest.QueryRow(t, dbURL, `SELECT t.archived_at IS NOT NULL, e.historical,
			(SELECT count(*) FROM pull_request_files WHERE vikunja_id = t.vikunja_id)
		FROM tasks t JOIN transcript_entries e USING (vikunja_id) WHERE t.vikunja_id = $1`,
		[]any{int64(importParent)}, &archived, &historical, &files)
	if archived || historical || files != 1 {
		t.Fatalf("archived %v, historical %v, %d pull request rows; want the 0012 rows as they were", archived,
			historical, files)
	}
	if r := importOrFail(t, s, imported(importParent, "<p>old</p>")); r.NewTask || r.EntriesAdded != 2 {
		t.Fatalf("import %+v, want the creation and the comment added to the existing task", r)
	}
}

// TestCommandEntriesReadAfterTheImportedHistory: the import, run after
// the web app's commands were recorded (a fan-out, the owner's message,
// and a start), writes the older Vikunja entries historical: they read
// first although their ids are later, the fan-out stays the task's last
// message and the start its newest entry.
func TestCommandEntriesReadAfterTheImportedHistory(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	fanOut := store.TranscriptEntry{TaskID: importParent, Key: "command/task/201/web-f", Source: store.SourceGordon,
		Kind: store.KindOwnerMessage, Author: "eric", Detail: "fan-out", Body: "both?"}
	start := store.TranscriptEntry{TaskID: importParent, Key: "command/task/201/web-s", Source: store.SourceGordon,
		Kind: store.KindCommand, Detail: "start claude-opus"}
	completeWith(t, s, "f", route.Decision{Outcome: route.Act}, store.Transcript{Entries: []store.TranscriptEntry{fanOut}})
	completeWith(t, s, "s", route.Decision{Outcome: route.Act}, store.Transcript{Entries: []store.TranscriptEntry{start}})
	importOrFail(t, s, imported(importParent, "<p>old</p>"))
	id, _, err := s.TaskByKey(ctx, importParent)
	if err != nil {
		t.Fatal(err)
	}
	_, recs, err := s.TaskTranscript(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range recs {
		got = append(got, string(r.Kind)+":"+r.Detail+":"+r.Body)
	}
	want := []string{"task_created::<p>desc</p>", "owner_message::<p>old</p>", "owner_message:fan-out:both?",
		"command:start claude-opus:"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if _, rest, err := s.TaskTranscript(ctx, id, recs[1].ID, 10); err != nil || len(rest) != 2 || rest[0].Body != "both?" {
		t.Fatalf("after the history: %+v, %v; want the commands", rest, err)
	}
	if msgs, err := s.LastMessages(ctx, []int64{id}); err != nil || len(msgs) != 1 || msgs[0].Entry.Body != "both?" {
		t.Fatalf("LastMessages = %+v, %v; want the fan-out", msgs, err)
	}
	if rt, err := s.RecentTranscript(ctx, importParent, nil, 1); err != nil || len(rt.Entries) != 1 ||
		rt.Entries[0].Detail != "start claude-opus" {
		t.Fatalf("RecentTranscript = %+v, %v; want the start", rt, err)
	}
}

// TestImportClosingASubtaskAddsNoEventToItsParent: an imported closed
// subtask (new, or an open row Vikunja closed) records no live "done" on
// its parent's transcript; the sync closing one still does.
func TestImportClosingASubtaskAddsNoEventToItsParent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	closed := imported(importChild, "<p>b</p>")
	closed.Close = store.StatusDone
	importOrFail(t, s, closed)
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'subtask_event'`); n != 0 {
		t.Fatalf("%d subtask events after importing a closed subtask, want none", n)
	}
	const openChild = 203
	open := imported(openChild, "<p>c</p>")
	open.Relations = []store.TaskRelation{{Task: openChild, Kind: store.RelationParent, Other: importParent}}
	importOrFail(t, s, open)
	open.Close = store.StatusWontDo
	importOrFail(t, s, open)
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'subtask_event'`); n != 0 {
		t.Fatalf("%d subtask events after the import closed an open subtask, want none", n)
	}
	const liveChild = 204
	live := imported(liveChild, "<p>d</p>")
	live.Relations = []store.TaskRelation{{Task: liveChild, Kind: store.RelationParent, Other: importParent}}
	importOrFail(t, s, live)
	if n, err := s.CloseTasks(ctx, []int64{liveChild}, store.StatusDone); err != nil || n != 1 {
		t.Fatalf("CloseTasks = %d, %v", n, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'subtask_event'
		AND vikunja_id = 201 AND detail = 'done' AND ref = '204'`); n != 1 {
		t.Fatalf("%d subtask events after the sync closed a subtask, want 1", n)
	}
}

// labelsOf are task key's labels, title to creator.
func labelsOf(t *testing.T, s *store.Store, key int64) map[string]string {
	t.Helper()
	g, ok, err := s.GordonTaskByKey(ctx, key)
	if err != nil || !ok {
		t.Fatalf("GordonTaskByKey(%d) = %v, %v", key, ok, err)
	}
	out := map[string]string{}
	for _, l := range g.Labels {
		out[l.Title] = l.CreatedBy
	}
	return out
}

// TestImportCopiesTheLabelsOfATaskWithNone: a task new to Gordon takes
// its snapshot's labels (a title carried twice keeps the label created
// first, one without a title is skipped); a later import changes none of
// them once it has some.
func TestImportCopiesTheLabelsOfATaskWithNone(t *testing.T) {
	s, _ := storetest.Open(t)
	it := imported(importParent, "<p>a</p>")
	it.Relations = nil
	it.Snapshot = json.RawMessage(`{"id":201,"labels":[
		{"id":7,"title":"pr open","created_by":{"username":"gordon"}},
		{"id":3,"title":"merge when green","created_by":{"username":"eric"}},
		{"id":9,"title":"merge when green","created_by":{"username":"mallory"}},
		{"id":4,"title":""},
		{"id":5,"title":"local"}]}`)
	importOrFail(t, s, it)
	want := map[string]string{"pr open": "gordon", "merge when green": "eric", "local": ""}
	if got := labelsOf(t, s, importParent); !reflect.DeepEqual(got, want) {
		t.Fatalf("labels %v, want %v", got, want)
	}
	it.Snapshot = json.RawMessage(`{"id":201,"labels":[{"id":8,"title":"discuss","created_by":{"username":"eric"}}]}`)
	importOrFail(t, s, it)
	if got := labelsOf(t, s, importParent); !reflect.DeepEqual(got, want) {
		t.Fatalf("labels after a re-import %v, want %v unchanged", got, want)
	}
}

// TestImportOfATaskWithoutLabelsCopiesNone: a snapshot whose labels are
// null copies nothing.
func TestImportOfATaskWithoutLabelsCopiesNone(t *testing.T) {
	s, _ := storetest.Open(t)
	it := imported(importParent, "<p>a</p>")
	it.Relations = nil
	it.Snapshot = json.RawMessage(`{"id":201,"labels":null}`)
	importOrFail(t, s, it)
	if got := labelsOf(t, s, importParent); len(got) != 0 {
		t.Fatalf("labels %v, want none", got)
	}
}
