package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// Tasks of the attachment copy tests: the source's and the copies'.
const (
	copySourceTask = 650
	copyTargetTask = 651
)

// copySources seeds the source task, with attachment a.png in three
// chunks and one recorded without content, and the target task; it
// returns the two attachments' ids.
func copySources(t *testing.T, s *store.Store, dbURL string) (stored, missing int64) {
	t.Helper()
	uploadTaskRow(t, s, copySourceTask)
	uploadTaskRow(t, s, copyTargetTask)
	stored = seedAttachment(t, dbURL, copySourceTask, "first-", "second-", "third")
	storetest.QueryRow(t, dbURL, `WITH u AS (INSERT INTO uploads (file_name, bytes, sha256)
			VALUES ('b.mov', 9, sha256('b')) RETURNING id)
		INSERT INTO task_attachments (upload_id, task_id, file_name, content_type, size, created_at, author, missing)
		SELECT u.id, $1, 'b.mov', 'video/quicktime', 9, now(), 'eric', $2 FROM u RETURNING id`,
		[]any{copySourceTask, store.MissingTooLarge}, &missing)
	return stored, missing
}

// TestCopyAttachmentsCopiesOnce: the source becomes the target's
// attachment, content (every chunk, in order) and author included,
// naming its source and no upload; the source stays; a second copy
// answers the same copy and stores nothing new.
func TestCopyAttachmentsCopiesOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	src, _ := copySources(t, s, dbURL)
	got, err := s.CopyAttachments(ctx, copyTargetTask, []int64{src})
	if err != nil || len(got) != 1 {
		t.Fatalf("CopyAttachments = %+v, %v", got, err)
	}
	want := store.StoredAttachment{ID: got[0].ID, FileName: "a.png", ContentType: "image/png", Size: 18,
		CreatedAt: got[0].CreatedAt, Author: "eric", Bytes: 18}
	if got[0] != want || got[0].ID == src {
		t.Fatalf("copy %+v, want %+v under a new id", got[0], want)
	}
	if _, data := content(t, s, got[0].ID); string(data) != "first-second-third" {
		t.Fatalf("content %q", data)
	}
	var from int64
	storetest.QueryRow(t, dbURL, `SELECT copied_from FROM task_attachments WHERE id = $1`, []any{got[0].ID}, &from)
	if from != src {
		t.Fatalf("copied_from %d, want %d", from, src)
	}
	again, err := s.CopyAttachments(ctx, copyTargetTask, []int64{src})
	if err != nil || !reflect.DeepEqual(again, got) {
		t.Fatalf("second CopyAttachments = %+v, %v; want %+v", again, err, got)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachment_chunks WHERE attachment_id = $1`, got[0].ID); n != 3 {
		t.Fatalf("%d chunks copied, want 3", n)
	}
	if list, err := s.TaskAttachments(ctx, copySourceTask); err != nil || len(list) != 2 || list[0].ID != src {
		t.Fatalf("source's TaskAttachments = %+v, %v; want both left", list, err)
	}
	if copied, err := s.AttachmentsCopied(ctx, copyTargetTask, []int64{src}); err != nil || !copied {
		t.Fatalf("AttachmentsCopied = %v, %v; want true", copied, err)
	}
}

// TestCopyAttachmentsRefusals: a task without a row, an unknown
// attachment and one without content copy nothing, not even the
// attachments before them in the list.
func TestCopyAttachmentsRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	src, missing := copySources(t, s, dbURL)
	for name, c := range map[string]struct {
		task int64
		ids  []int64
		want error
	}{
		"no task row": {copyTargetTask + 100, []int64{src}, store.ErrCopyTask},
		"unknown":     {copyTargetTask, []int64{src, missing + 100}, store.ErrNoAttachment},
		"no content":  {copyTargetTask, []int64{src, missing}, store.ErrNoAttachment},
	} {
		if _, err := s.CopyAttachments(ctx, c.task, c.ids); !errors.Is(err, c.want) {
			t.Errorf("%s: CopyAttachments = %v, want %v", name, err, c.want)
		}
	}
	if list, err := s.TaskAttachments(ctx, copyTargetTask); err != nil || len(list) != 0 {
		t.Fatalf("target's TaskAttachments = %+v, %v; want none", list, err)
	}
	if copied, err := s.AttachmentsCopied(ctx, copyTargetTask, []int64{src}); err != nil || copied {
		t.Fatalf("AttachmentsCopied = %v, %v; want false", copied, err)
	}
}

// TestAttachmentOwner: an attachment's task and metadata, with or
// without content; an unknown id is ErrNoAttachment.
func TestAttachmentOwner(t *testing.T) {
	s, dbURL := storetest.Open(t)
	src, missing := copySources(t, s, dbURL)
	if task, a, err := s.AttachmentOwner(ctx, src); err != nil || task != copySourceTask || a.ID != src || a.Bytes != 18 {
		t.Fatalf("AttachmentOwner(%d) = %d, %+v, %v", src, task, a, err)
	}
	if task, a, err := s.AttachmentOwner(ctx, missing); err != nil || task != copySourceTask ||
		a.Missing != store.MissingTooLarge {
		t.Fatalf("AttachmentOwner(%d) = %d, %+v, %v", missing, task, a, err)
	}
	if _, _, err := s.AttachmentOwner(ctx, missing+100); !errors.Is(err, store.ErrNoAttachment) {
		t.Fatalf("AttachmentOwner of an unknown id = %v, want %v", err, store.ErrNoAttachment)
	}
}

// TestCopiedAttachmentSurvivesItsSource: deleting the source's task
// leaves the copy and its content.
func TestCopiedAttachmentSurvivesItsSource(t *testing.T) {
	s, dbURL := storetest.Open(t)
	src, _ := copySources(t, s, dbURL)
	got, err := s.CopyAttachments(ctx, copyTargetTask, []int64{src})
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `DELETE FROM tasks WHERE id = $1`, copySourceTask)
	if _, data := content(t, s, got[0].ID); string(data) != "first-second-third" {
		t.Fatalf("content %q after the source's deletion", data)
	}
}

// TestAttachmentCopyGrants: the worker reads an attachment's task and
// copies it into another task's attachments; the web role cannot insert
// a copy.
func TestAttachmentCopyGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	src, _ := copySources(t, owner, dbURL)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if task, _, err := ws.AttachmentOwner(ctx, src); err != nil || task != copySourceTask {
		t.Fatalf("worker AttachmentOwner = %d, %v", task, err)
	}
	if _, err := ws.CopyAttachments(ctx, copyTargetTask, []int64{src}); err != nil {
		t.Fatalf("worker CopyAttachments: %v", err)
	}
	if copied, err := ws.AttachmentsCopied(ctx, copyTargetTask, []int64{src}); err != nil || !copied {
		t.Fatalf("worker AttachmentsCopied = %v, %v", copied, err)
	}
	deniedAs(t, dbURL, web, `INSERT INTO task_attachments
			(copied_from, task_id, file_name, content_type, size, created_at, author, bytes, sha256)
		VALUES (1, 1, 'a', '', 1, now(), '', 1, sha256('a'))`)
}
