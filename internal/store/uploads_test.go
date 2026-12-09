package store_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// uploadTask is the Vikunja id of the task the uploads are attached to.
const uploadTask = 640

var uploadAt = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

// attachment is upload id attached to uploadTask as Vikunja attachment
// att.
func attachment(id, att int64) store.UploadAttachment {
	return store.UploadAttachment{Upload: id, Task: uploadTask, Attachment: att, FileName: "1-shot.png",
		CreatedAt: uploadAt, Author: "gordon"}
}

// shortChunkTail is the bytes past whole chunks in an upload whose last
// chunk is short.
const shortChunkTail = 5

// TestStoreUploadRoundTrips: content over a chunk, whole chunks or a
// short last one, is stored in order and read back whole with its
// metadata.
func TestStoreUploadRoundTrips(t *testing.T) {
	s, dbURL := storetest.Open(t)
	whole := bytes.Repeat([]byte("0123456789"), store.AttachmentChunkBytes/5)
	short := append(slices.Clone(whole), bytes.Repeat([]byte("x"), shortChunkTail)...)
	for name, c := range map[string]struct {
		data   []byte
		chunks int
	}{"whole chunks": {whole, 2}, "short last chunk": {short, 3}} {
		t.Run(name, func(t *testing.T) {
			u, err := s.StoreUpload(ctx, "shot.png", "image/png", c.data)
			if err != nil || u.ID <= 0 || u.FileName != "shot.png" || u.ContentType != "image/png" ||
				u.Bytes != int64(len(c.data)) {
				t.Fatalf("StoreUpload = %+v, %v", u, err)
			}
			if n := count(t, dbURL, `SELECT count(*) FROM upload_chunks WHERE upload_id = $1`, u.ID); n != c.chunks {
				t.Fatalf("%d chunks, want %d", n, c.chunks)
			}
			got, content, err := s.UploadContent(ctx, u.ID)
			if err != nil || got != u || !bytes.Equal(content, c.data) {
				t.Fatalf("UploadContent = %+v, %d bytes, %v; want %+v, %d bytes", got, len(content), err, u, len(c.data))
			}
		})
	}
}

// TestStoreUploadRefusals: no name, a name too long, no content and too
// much content store nothing.
func TestStoreUploadRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	for name, c := range map[string]struct {
		name    string
		content []byte
	}{
		"no name":       {"", []byte("x")},
		"long name":     {strings.Repeat("a", store.MaxUploadNameBytes+1), []byte("x")},
		"no content":    {"a.png", nil},
		"too much data": {"a.png", make([]byte, store.MaxUploadBytes+1)},
	} {
		if _, err := s.StoreUpload(ctx, c.name, "image/png", c.content); !errors.Is(err, store.ErrBadUpload) {
			t.Errorf("%s: StoreUpload = %v, want ErrBadUpload", name, err)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM uploads`); n != 0 {
		t.Fatalf("%d uploads stored", n)
	}
}

// TestMissingUploads: the ids with no upload, in the order asked.
func TestMissingUploads(t *testing.T) {
	s, _ := storetest.Open(t)
	u, err := s.StoreUpload(ctx, "a.png", "image/png", []byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.MissingUploads(ctx, []int64{u.ID + 7, u.ID, u.ID + 3})
	if err != nil || !slices.Equal(got, []int64{u.ID + 7, u.ID + 3}) {
		t.Fatalf("MissingUploads = %v, %v", got, err)
	}
	if got, err := s.MissingUploads(ctx, []int64{u.ID}); err != nil || len(got) != 0 {
		t.Fatalf("MissingUploads(stored) = %v, %v", got, err)
	}
	if _, _, err := s.UploadContent(ctx, u.ID+7); !errors.Is(err, store.ErrNoUpload) {
		t.Fatalf("UploadContent(unknown) = %v, want ErrNoUpload", err)
	}
}

// TestAttachUploadCopiesOnce: the upload becomes the task's stored
// attachment, content included; a second copy changes nothing; a task
// without a row and an unknown upload are refused.
func TestAttachUploadCopiesOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	u, err := s.StoreUpload(ctx, "shot.png", "image/png", []byte("png bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AttachUpload(ctx, attachment(u.ID, 77)); !errors.Is(err, store.ErrUploadTask) {
		t.Fatalf("AttachUpload without a task row = %v, want ErrUploadTask", err)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(uploadTask, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachUpload(ctx, attachment(u.ID+1, 78)); !errors.Is(err, store.ErrNoUpload) {
		t.Fatalf("AttachUpload of an unknown upload = %v, want ErrNoUpload", err)
	}
	for range 2 {
		if err := s.AttachUpload(ctx, attachment(u.ID, 77)); err != nil {
			t.Fatalf("AttachUpload: %v", err)
		}
	}
	of, err := s.AttachmentsOf(ctx, uploadTask)
	if err != nil || len(of) != 1 {
		t.Fatalf("AttachmentsOf = %+v, %v", of, err)
	}
	a := of[77]
	want := store.StoredAttachment{ID: a.ID, VikunjaID: 77, FileName: "1-shot.png", ContentType: "image/png",
		Size: 9, CreatedAt: uploadAt, Author: "gordon", Bytes: 9}
	if !a.CreatedAt.Equal(uploadAt) {
		t.Fatalf("created %v, want %v", a.CreatedAt, uploadAt)
	}
	a.CreatedAt = uploadAt
	if a != want {
		t.Fatalf("attachment %+v, want %+v", a, want)
	}
	if _, data := content(t, s, a.ID); string(data) != "png bytes" {
		t.Fatalf("content %q", data)
	}
	var path string
	var sum []byte
	storetest.QueryRow(t, dbURL, `SELECT source_path, sha256 FROM task_attachments WHERE id = $1`, []any{a.ID},
		&path, &sum)
	if path != "/tasks/640/attachments/77" {
		t.Fatalf("source_path %q", path)
	}
	if want := sha256.Sum256([]byte("png bytes")); !bytes.Equal(sum, want[:]) {
		t.Fatalf("sha256 %x, want %x", sum, want)
	}
}

// TestUploadGrants: the web role stores and reads uploads, never changes
// or deletes them; the worker reads them and copies them into a task's
// attachments, and neither stores nor deletes one.
func TestUploadGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	u, err := webStore.StoreUpload(ctx, "shot.png", "image/png", []byte("png"))
	if err != nil {
		t.Fatalf("web StoreUpload: %v", err)
	}
	if missing, err := webStore.MissingUploads(ctx, []int64{u.ID}); err != nil || len(missing) != 0 {
		t.Fatalf("web MissingUploads = %v, %v", missing, err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, err := ws.SyncTasks(ctx, []store.TaskRow{taskRow(uploadTask, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if _, data, err := ws.UploadContent(ctx, u.ID); err != nil || string(data) != "png" {
		t.Fatalf("worker UploadContent = %q, %v", data, err)
	}
	if err := ws.AttachUpload(ctx, attachment(u.ID, 5)); err != nil {
		t.Fatalf("worker AttachUpload: %v", err)
	}
	if ids, err := ws.StoredAttachmentIDs(ctx, []int64{5}); err != nil || ids[5] == 0 {
		t.Fatalf("worker StoredAttachmentIDs = %v, %v", ids, err)
	}
	deniedAs(t, dbURL, web, `UPDATE uploads SET file_name = 'x'`, `DELETE FROM upload_chunks`, `DELETE FROM uploads`)
	deniedAs(t, dbURL, worker, `INSERT INTO uploads (file_name, bytes, sha256) VALUES ('a', 1, sha256('a'))`,
		`DELETE FROM uploads`, `DELETE FROM task_attachments`, `UPDATE task_attachments SET author = 'x'`)
}

// deniedAs runs each statement as role and fails unless it is refused.
func deniedAs(t *testing.T, dbURL, role string, stmts ...string) {
	t.Helper()
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, role, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range stmts {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("%s = %v, want permission denied", q, err)
		}
	}
}
