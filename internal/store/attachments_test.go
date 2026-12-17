package store_test

import (
	"bytes"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// content reads attachment id's stored content.
func content(t *testing.T, s *store.Store, id int64) (store.StoredAttachment, []byte) {
	t.Helper()
	var meta store.StoredAttachment
	var buf bytes.Buffer
	err := s.AttachmentContent(ctx, id, func(a store.StoredAttachment) error { meta = a; return nil },
		func(chunk []byte) error { buf.Write(chunk); return nil })
	if err != nil {
		t.Fatalf("AttachmentContent %d: %v", id, err)
	}
	return meta, buf.Bytes()
}

// seedImportedAttachment records an attachment of Vikunja task task's
// row with its content in one chunk, as the retired Vikunja import
// stored it, and returns its id.
func seedImportedAttachment(t *testing.T, dbURL string, task int64, content string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO task_attachments
			(vikunja_id, task_id, file_name, content_type, size, created_at, author, source_path, bytes, sha256, missing)
		SELECT 1, id, 'a.png', 'image/png', $2, $3, 'eric', '/tasks/201/attachments/1', $2, sha256($4::bytea), ''
		FROM tasks WHERE task_key = $1 RETURNING id`,
		[]any{task, len(content), importBase, []byte(content)}, &id)
	storetest.Exec(t, dbURL, `INSERT INTO task_attachment_chunks (attachment_id, n, data) VALUES ($1, 0, $2)`,
		id, []byte(content))
	return id
}

// TestImportedAttachmentGrants: the web role reads imported attachments,
// the worker writes none of the import's tables but may unarchive a task.
func TestImportedAttachmentGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE task_key = $1`, int64(importParent))
	storetest.Exec(t, dbURL, `INSERT INTO vikunja_imports (vikunja_id, task_id, vikunja_project_id, snapshot)
		SELECT $1, id, $2, '{}' FROM tasks WHERE task_key = $1`, int64(importParent), int64(importProject))
	attachment := seedImportedAttachment(t, dbURL, importParent, "png")
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	if _, got := content(t, webStore, attachment); string(got) != "png" {
		t.Fatalf("web read %q", got)
	}
	gordonID, _, err := owner.TaskByKey(ctx, importParent)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := webStore.TaskAttachments(ctx, gordonID); err != nil || len(list) != 1 {
		t.Fatalf("web TaskAttachments = %+v, %v", list, err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, err := ws.SyncTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatalf("worker sync of an archived task: %v", err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`DELETE FROM vikunja_imports`, `UPDATE task_attachments SET missing = 'x'`,
		`DELETE FROM task_attachment_chunks`, `UPDATE tasks SET description_format = 'markdown'`,
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	if _, err := wconn.Exec(ctx, `DELETE FROM task_attachments`); !denied(err) {
		t.Errorf("web DELETE task_attachments = %v, want permission denied", err)
	}
}
