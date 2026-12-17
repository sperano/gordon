package store_test

import (
	"reflect"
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
	importProject = 9
)

// The v2 versions of the pull request files' migration and of the
// import's, which follows it.
const (
	pullRequestFilesVersion = 12
	vikunjaImportVersion    = 13
)

// TestVikunjaImportMigrationFollowsPullRequestFiles: the import's
// migration is v2 0013, after 0012_pull_request_files; a database at 0012
// applies it and the rest of the v2 track, keeps its rows (a task not archived, an entry not
// historical, a pull request's files).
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
			(SELECT count(*) FROM pull_request_files WHERE vikunja_id = t.task_key)
		FROM tasks t JOIN transcript_entries e ON e.vikunja_id = t.task_key WHERE t.task_key = $1`,
		[]any{int64(importParent)}, &archived, &historical, &files)
	if archived || historical || files != 1 {
		t.Fatalf("archived %v, historical %v, %d pull request rows; want the 0012 rows as they were", archived,
			historical, files)
	}
}

// seedHistory records an imported task's history on the task of key, as
// the retired Vikunja import wrote it: its creation and one comment, both
// historical, at importBase and an hour later.
func seedHistory(t *testing.T, dbURL string, key int64) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
			(vikunja_id, at, source, kind, author, body, key, historical)
		VALUES ($1, $2, 'vikunja', 'task_created', 'eric', '<p>desc</p>', 'vikunja/task.created/201', true),
			($1, $3, 'vikunja', 'owner_message', 'eric', '<p>old</p>', 'vikunja/comment/2010', true)`,
		key, importBase, importBase.Add(time.Hour))
}

// TestCommandEntriesReadAfterTheImportedHistory: imported Vikunja entries
// recorded historical after the web app's commands (a fan-out, the
// owner's message, and a start) read first although their ids are later,
// the fan-out stays the task's last message and the start its newest
// entry.
func TestCommandEntriesReadAfterTheImportedHistory(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	fanOut := store.TranscriptEntry{TaskID: importParent, Key: "command/task/201/web-f", Source: store.SourceGordon,
		Kind: store.KindOwnerMessage, Author: "eric", Detail: "fan-out", Body: "both?"}
	start := store.TranscriptEntry{TaskID: importParent, Key: "command/task/201/web-s", Source: store.SourceGordon,
		Kind: store.KindCommand, Detail: "start claude-opus"}
	completeWith(t, s, "f", route.Decision{Outcome: route.Act}, store.Transcript{Entries: []store.TranscriptEntry{fanOut}})
	completeWith(t, s, "s", route.Decision{Outcome: route.Act}, store.Transcript{Entries: []store.TranscriptEntry{start}})
	id, _, err := s.TaskByKey(ctx, importParent)
	if err != nil {
		t.Fatal(err)
	}
	seedHistory(t, dbURL, importParent)
	recs, err := s.TaskTranscript(ctx, id, 0, 10)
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
	if rest, err := s.TaskTranscript(ctx, id, recs[1].ID, 10); err != nil || len(rest) != 2 || rest[0].Body != "both?" {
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
