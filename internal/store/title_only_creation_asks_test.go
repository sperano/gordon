package store_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const titleOnlyCreationAsks = "202612170013_title_only_creation_asks.sql"

// TestTitleOnlyCreationAsksMigration marks only the retained first ask of an
// existing task created without a description, using its original title after
// the task is renamed.
func TestTitleOnlyCreationAsksMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, titleOnlyCreationAsks); err != nil {
		t.Fatal(err)
	}
	id := createAskTask(t, s, dbURL, "web-create", "Original title", "", "ask")
	described := createAskTask(t, s, dbURL, "described", "Described", "Do it", "ask")
	started := createAskTask(t, s, dbURL, "started", "Started", "", "start")
	mismatched := createAskTask(t, s, dbURL, "mismatched", "Expected", "", "ask")
	wrongKind := createAskTask(t, s, dbURL, "wrong-kind", "Wrong kind", "", "ask")
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Renamed title' WHERE id = $1`, id)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(vikunja_id, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $2),
		       ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $3),
		       ($4, 'gordon', 'owner_message', 'eric', 'ask', 'Described', $5),
		       ($6, 'gordon', 'owner_message', 'eric', 'ask', 'Started', $7),
		       ($8, 'gordon', 'owner_message', 'eric', 'ask', 'Different', $9)`,
		id, creationAskKey(id), "command/task/"+strconv.FormatInt(id, 10)+"/web-later",
		described, creationAskKey(described), started, creationAskKey(started),
		mismatched, creationAskKey(mismatched))
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	entries, err := s.TaskTranscript(ctx, id, 0, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("TaskTranscript = %+v, %v; want creation and later asks", entries, err)
	}
	if entries[0].Ref != "creation/title-only" || entries[1].Ref != "" {
		t.Fatalf("ask refs = %q, %q; want only creation ask marked", entries[0].Ref, entries[1].Ref)
	}
	assertAskRef(t, s, described, "")
	assertAskRef(t, s, started, "")
	assertAskRef(t, s, mismatched, "")
	storetest.Exec(t, dbURL, `DELETE FROM transcript_entries WHERE key IN ($1, $2, $3, $4)`,
		creationAskKey(id), creationAskKey(described), creationAskKey(started), creationAskKey(mismatched))
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(task_key, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $2),
		       ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $3),
		       ($4, 'gordon', 'comment', 'eric', 'ask', 'Wrong kind', $5),
		       ($6, 'gordon', 'owner_message', 'eric', 'ask', 'Described', $7),
		       ($8, 'gordon', 'owner_message', 'eric', 'ask', 'Started', $9),
		       ($10, 'gordon', 'owner_message', 'eric', 'ask', 'Different', $11)`,
		id, creationAskKey(id), postMigrationAskKey(id), wrongKind, creationAskKey(wrongKind),
		described, creationAskKey(described), started, creationAskKey(started),
		mismatched, creationAskKey(mismatched))
	assertEntryRef(t, dbURL, creationAskKey(id), "creation/title-only")
	assertEntryRef(t, dbURL, postMigrationAskKey(id), "")
	assertEntryRef(t, dbURL, creationAskKey(wrongKind), "")
	assertAskRef(t, s, described, "")
	assertAskRef(t, s, started, "")
	assertAskRef(t, s, mismatched, "")
}

// TestTitleOnlyCreationAsksLateMigrationBeforeVikunjaDrop reproduces a
// deployment that applies the title-only migration late, after the
// migrations keyed after it, and in the same Migrate call before
// dropTaskKeyVikunjaID, which drops the transcript_entries.vikunja_id its
// backfill reads: every deployment applied it before that migration.
func TestTitleOnlyCreationAsksLateMigrationBeforeVikunjaDrop(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, titleOnlyCreationAsks); err != nil {
		t.Fatal(err)
	}
	id := createAskTask(t, s, dbURL, "late", "Late migration", "", "ask")
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(vikunja_id, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Late migration', $2)`,
		id, creationAskKey(id))
	storetest.Exec(t, dbURL, `INSERT INTO schema_migrations_v2 (version, name)
		SELECT max(version) + 1, $1 FROM schema_migrations_v2`, titleOnlyCreationAsks)
	names := store.MigrationNamesV2()
	applyV2Between(t, s, names[slices.Index(names, titleOnlyCreationAsks)+1], dropTaskKeyVikunjaID)
	storetest.Exec(t, dbURL, `DELETE FROM schema_migrations_v2 WHERE name = $1`, titleOnlyCreationAsks)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{titleOnlyCreationAsks, dropTaskKeyVikunjaID} {
		var applied bool
		storetest.QueryRow(t, dbURL, `SELECT EXISTS (SELECT 1 FROM schema_migrations_v2 WHERE name = $1)`,
			[]any{name}, &applied)
		if !applied {
			t.Fatalf("migration %s was not applied", name)
		}
	}
	assertAskRef(t, s, id, "creation/title-only")
}

func createAskTask(t *testing.T, s *store.Store, dbURL, key, title, description, then string) int64 {
	t.Helper()
	deliveryKey := "command/project/gordon/" + key
	detail, err := json.Marshal(map[string]string{"title": title, "description": description, "then": then, "message": title})
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO inbox
		(source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('command', $1, $1, 'command/project', '', '{}', '{}')`, deliveryKey)
	storetest.Exec(t, dbURL, `INSERT INTO actions
		(inbox_id, key, kind, target, value, detail, family, state)
		SELECT id, 'create-task:vikunja/project/7:' || $1, 'create-task',
			'vikunja/project/7', $1, $2, 'command', 'done'
		FROM inbox WHERE delivery_key = $3`, key, detail, deliveryKey)
	// A raw insert, not CreateGordonTask: the schema stops before this
	// migration, and the store's insert writes columns later ones add.
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key)
		VALUES ('gordon', $1, 'backlog', 'do', $2) RETURNING id`, []any{title, "task:7/" + key}, &id)
	return id
}

func assertAskRef(t *testing.T, s *store.Store, task int64, want string) {
	t.Helper()
	entries, err := s.TaskTranscript(ctx, task, 0, 10)
	if err != nil || len(entries) != 1 || entries[0].Ref != want {
		t.Fatalf("task %d entries = %+v, %v; want one ask with ref %q", task, entries, err, want)
	}
}

func assertEntryRef(t *testing.T, dbURL, key, want string) {
	t.Helper()
	var got string
	storetest.QueryRow(t, dbURL, `SELECT ref FROM transcript_entries WHERE key = $1`, []any{key}, &got)
	if got != want {
		t.Fatalf("entry %q ref = %q; want %q", key, got, want)
	}
}

func creationAskKey(task int64) string {
	return "command/task/" + strconv.FormatInt(task, 10) + "/gordon-new-task"
}

func postMigrationAskKey(task int64) string {
	return "command/task/" + strconv.FormatInt(task, 10) + "/web-after-migration"
}
