package store_test

import (
	"bytes"
	"errors"
	"strings"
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

// seedAttachment records an attachment of task task's row, copied from
// a new upload, with its content in chunks, and returns its id. The
// chunks are inserted last first, so a read that ignores their order
// reads them reversed.
func seedAttachment(t *testing.T, dbURL string, task int64, chunks ...string) int64 {
	t.Helper()
	content := strings.Join(chunks, "")
	var id int64
	storetest.QueryRow(t, dbURL, `WITH u AS (INSERT INTO uploads (file_name, content_type, bytes, sha256, author)
			VALUES ('a.png', 'image/png', $2, sha256($4::bytea), 'eric') RETURNING id)
		INSERT INTO task_attachments
			(upload_id, task_id, file_name, content_type, size, created_at, author, bytes, sha256, missing)
		SELECT u.id, t.id, 'a.png', 'image/png', $2, $3, 'eric', $2, sha256($4::bytea), ''
		FROM tasks t, u WHERE t.task_key = $1 RETURNING id`,
		[]any{task, len(content), importBase, []byte(content)}, &id)
	for n := len(chunks) - 1; n >= 0; n-- {
		storetest.Exec(t, dbURL, `INSERT INTO task_attachment_chunks (attachment_id, n, data) VALUES ($1, $2, $3)`,
			id, n, []byte(chunks[n]))
	}
	return id
}

// TestAttachmentContentReadsChunksInOrder: the content is written chunk
// by chunk in their order, whatever order they were inserted in.
func TestAttachmentContentReadsChunksInOrder(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	id := seedAttachment(t, dbURL, importParent, "first-", "second-", "third")
	var chunks []string
	err := owner.AttachmentContent(ctx, id, func(store.StoredAttachment) error { return nil },
		func(chunk []byte) error { chunks = append(chunks, string(chunk)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"first-", "second-", "third"}; strings.Join(chunks, "|") != strings.Join(want, "|") {
		t.Fatalf("chunks %q, want %q", chunks, want)
	}
}

// TestAttachmentContentWithoutContent: an unknown id, and an attachment
// recorded without its content, are ErrNoAttachment, before start.
func TestAttachmentContentWithoutContent(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	var missing int64
	storetest.QueryRow(t, dbURL, `WITH u AS (INSERT INTO uploads (file_name, bytes, sha256)
			VALUES ('b.png', 9, sha256('b')) RETURNING id)
		INSERT INTO task_attachments (upload_id, task_id, file_name, content_type, size, created_at, author, missing)
		SELECT u.id, t.id, 'b.png', 'image/png', 9, $2, 'eric', $3
		FROM tasks t, u WHERE t.task_key = $1 RETURNING id`,
		[]any{int64(importParent), importBase, store.MissingTooLarge}, &missing)
	for _, id := range []int64{missing, missing + 1} {
		started := false
		err := owner.AttachmentContent(ctx, id, func(store.StoredAttachment) error { started = true; return nil },
			func([]byte) error { t.Fatalf("attachment %d wrote a chunk", id); return nil })
		if !errors.Is(err, store.ErrNoAttachment) || started {
			t.Errorf("AttachmentContent %d = %v (started %v), want ErrNoAttachment before start", id, err, started)
		}
	}
}

// TestAttachmentGrants: the web role reads attachments and deletes
// none; the worker updates and deletes none, and its task sync of an
// archived task still succeeds.
func TestAttachmentGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE task_key = $1`, int64(importParent))
	attachment := seedAttachment(t, dbURL, importParent, "png")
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
	if _, err := ws.SeedTasks(ctx, []store.TaskRow{taskRow(importParent, store.StatusBacklog)}, nil); err != nil {
		t.Fatalf("worker sync of an archived task: %v", err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`UPDATE task_attachments SET missing = 'x'`,
		`DELETE FROM task_attachment_chunks`,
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
