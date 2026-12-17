package store_test

import (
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
	storetest.Exec(t, dbURL, `INSERT INTO inbox
		(source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('command', 'command/project/gordon/web-create', 'command/project/gordon/web-create',
			'command/project', '', '{}', '{}')`)
	storetest.Exec(t, dbURL, `INSERT INTO actions
		(inbox_id, key, kind, target, value, detail, family, state)
		SELECT id, 'create-task:vikunja/project/7:web-create', 'create-task',
			'vikunja/project/7', 'web-create',
			'{"title":"Original title","description":"","then":"ask","message":"Original title"}',
			'command', 'done'
		FROM inbox WHERE delivery_key = 'command/project/gordon/web-create'`)
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{
		CreateKey: "task:7/web-create",
		Row:       store.TaskRow{Project: "gordon", Title: "Original title"},
	})
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'Renamed title' WHERE id = $1`, id)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(vikunja_id, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $2),
		       ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $3)`,
		id, creationAskKey(id), "command/task/"+strconv.FormatInt(id, 10)+"/web-later")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	_, entries, err := s.TaskTranscript(ctx, id, 0, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("TaskTranscript = %+v, %v; want creation and later asks", entries, err)
	}
	if entries[0].Ref != "creation/title-only" || entries[1].Ref != "" {
		t.Fatalf("ask refs = %q, %q; want only creation ask marked", entries[0].Ref, entries[1].Ref)
	}
	storetest.Exec(t, dbURL, `DELETE FROM transcript_entries WHERE key = $1`, creationAskKey(id))
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries
		(vikunja_id, source, kind, author, detail, body, key)
		VALUES ($1, 'gordon', 'owner_message', 'eric', 'ask', 'Original title', $2)`, id, creationAskKey(id))
	_, entries, err = s.TaskTranscript(ctx, id, 0, 10)
	if err != nil || len(entries) != 2 || entries[1].Ref != "creation/title-only" {
		t.Fatalf("rolling-deployment ask = %+v, %v; want inserted creation ask marked", entries, err)
	}
}

func creationAskKey(task int64) string {
	return "command/task/" + strconv.FormatInt(task, 10) + "/gordon-new-task"
}
