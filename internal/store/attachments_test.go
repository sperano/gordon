package store_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func attachmentMeta(id int64) store.AttachmentMeta {
	return store.AttachmentMeta{VikunjaID: id, Task: importParent, FileName: "a.png", ContentType: "image/png",
		Size: 10, CreatedAt: importBase, Author: "eric", SourcePath: "/tasks/201/attachments/1"}
}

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

// TestImportAttachmentStoresChunks: content over a chunk is stored in
// order, a second import keeps the first, one over the cap and one gone
// are recorded without content, and a task without a row is refused.
func TestImportAttachmentStoresChunks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	data := bytes.Repeat([]byte("0123456789"), store.AttachmentChunkBytes/5)
	a, err := s.ImportAttachment(ctx, attachmentMeta(1), bytes.NewReader(data), int64(len(data)))
	if err != nil || a.Missing != "" || a.Bytes != int64(len(data)) {
		t.Fatalf("ImportAttachment = %+v, %v", a, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachment_chunks`); n != 2 {
		t.Fatalf("%d chunks, want 2", n)
	}
	if meta, got := content(t, s, a.ID); !bytes.Equal(got, data) || meta.FileName != "a.png" {
		t.Fatalf("content of %d bytes, meta %+v", len(got), meta)
	}
	again, err := s.ImportAttachment(ctx, attachmentMeta(1), strings.NewReader("other"), 100)
	if err != nil || again.ID != a.ID || again.Bytes != a.Bytes {
		t.Fatalf("second import = %+v, %v; want the first kept", again, err)
	}
	big, err := s.ImportAttachment(ctx, attachmentMeta(2), strings.NewReader("too large"), 3)
	if err != nil || big.Missing != store.MissingTooLarge || big.Bytes != 0 {
		t.Fatalf("too large = %+v, %v", big, err)
	}
	if err := s.RecordMissingAttachment(ctx, attachmentMeta(3), store.MissingGone); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachment_chunks`); n != 2 {
		t.Fatalf("%d chunks, want only the stored attachment's", n)
	}
	if err := s.AttachmentContent(ctx, big.ID, nil, nil); !errors.Is(err, store.ErrNoAttachment) {
		t.Fatalf("content of a missing one: %v", err)
	}
	ids, err := s.StoredAttachmentIDs(ctx, []int64{1, 2, 3, 4})
	if err != nil || len(ids) != 1 || ids[1] != a.ID {
		t.Fatalf("StoredAttachmentIDs = %v, %v", ids, err)
	}
	of, err := s.AttachmentsOf(ctx, importParent)
	if err != nil || len(of) != 3 || of[3].Missing != store.MissingGone {
		t.Fatalf("AttachmentsOf = %+v, %v", of, err)
	}
	orphan := attachmentMeta(5)
	orphan.Task = 999
	if _, err := s.ImportAttachment(ctx, orphan, strings.NewReader("x"), 10); !errors.Is(err, store.ErrAttachmentTask) {
		t.Fatalf("attachment of no task: %v", err)
	}
}

// failingReader fails after its content, like a download cut short.
type failingReader struct{ r io.Reader }

func (f failingReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err == io.EOF {
		return n, errors.New("connection reset")
	}
	return n, err
}

// TestInterruptedAttachmentLeavesNothing: a download that fails midway
// stores no row, so the next run imports it whole.
func TestInterruptedAttachmentLeavesNothing(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	data := bytes.Repeat([]byte("x"), store.AttachmentChunkBytes+1)
	if _, err := s.ImportAttachment(ctx, attachmentMeta(1), failingReader{bytes.NewReader(data)}, 1<<30); err == nil {
		t.Fatal("a failed download was stored")
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 0 {
		t.Fatalf("%d attachment rows after a failed download, want 0", n)
	}
	if a, err := s.ImportAttachment(ctx, attachmentMeta(1), bytes.NewReader(data), 1<<30); err != nil || a.Bytes != int64(len(data)) {
		t.Fatalf("retry = %+v, %v", a, err)
	}
}

// TestImportGrants: the web role reads the attachments, the worker
// writes none of the import's tables but may unarchive a task.
func TestImportGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	it := imported(importParent, "<p>a</p>")
	it.Archived = true
	importOrFail(t, owner, it)
	a, err := owner.ImportAttachment(ctx, attachmentMeta(1), strings.NewReader("png"), 10)
	if err != nil {
		t.Fatal(err)
	}
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	if _, got := content(t, webStore, a.ID); string(got) != "png" {
		t.Fatalf("web read %q", got)
	}
	gordonID, _, err := owner.TaskByVikunjaID(ctx, importParent)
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

// TestAttachmentWithoutContentIsReplaced: a row recorded without content
// takes the content once it fits, in one transaction: a failed download
// leaves it as it was, a stored one is never replaced, and its reason
// follows a later record.
func TestAttachmentWithoutContentIsReplaced(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	big, err := s.ImportAttachment(ctx, attachmentMeta(1), strings.NewReader("too large"), 3)
	if err != nil || big.Missing != store.MissingTooLarge {
		t.Fatalf("too large = %+v, %v", big, err)
	}
	if _, err := s.ImportAttachment(ctx, attachmentMeta(1), failingReader{strings.NewReader("abc")}, 100); err == nil {
		t.Fatal("a failed download was stored")
	}
	if of, err := s.AttachmentsOf(ctx, importParent); err != nil || of[1].Missing != store.MissingTooLarge || of[1].ID != big.ID {
		t.Fatalf("after a failed retry: %+v, %v", of[1], err)
	}
	got, err := s.ImportAttachment(ctx, attachmentMeta(1), strings.NewReader("too large"), 100)
	if err != nil || got.ID != big.ID || got.Missing != "" || got.Bytes != int64(len("too large")) {
		t.Fatalf("retry with a larger cap = %+v, %v", got, err)
	}
	if _, data := content(t, s, got.ID); string(data) != "too large" {
		t.Fatalf("content %q", data)
	}
	if err := s.RecordMissingAttachment(ctx, attachmentMeta(1), store.MissingGone); err != nil {
		t.Fatal(err)
	}
	if of, _ := s.AttachmentsOf(ctx, importParent); of[1].Missing != "" {
		t.Fatalf("a stored attachment was marked %q", of[1].Missing)
	}
	if err := s.RecordMissingAttachment(ctx, attachmentMeta(2), store.MissingTooLarge); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMissingAttachment(ctx, attachmentMeta(2), store.MissingGone); err != nil {
		t.Fatal(err)
	}
	if of, _ := s.AttachmentsOf(ctx, importParent); of[2].Missing != store.MissingGone {
		t.Fatalf("reason %q, want the latest", of[2].Missing)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
}
