package store_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// uploadTask is the key of the task the uploads are attached to.
const uploadTask = 640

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
			u, err := s.StoreUpload(ctx, "shot.png", "image/png", "eric", c.data)
			if err != nil || u.ID <= 0 || u.FileName != "shot.png" || u.ContentType != "image/png" ||
				u.Bytes != int64(len(c.data)) || u.Author != "eric" {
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
		if _, err := s.StoreUpload(ctx, c.name, "image/png", "", c.content); !errors.Is(err, store.ErrBadUpload) {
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
	u, err := s.StoreUpload(ctx, "a.png", "image/png", "", []byte("a"))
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

// uploadTaskRow writes uploadTask's row and answers its Gordon id.
func uploadTaskRow(t *testing.T, s *store.Store, taskID int64) int64 {
	t.Helper()
	if _, err := s.SeedTasks(ctx, []store.TaskRow{taskRow(taskID, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	return taskID
}

// TestCopyUploadsCopiesOnce: each upload becomes the task's stored
// attachment, in order, content and author included, naming the upload
// it was copied from and no imported attachment; a second copy answers the same attachments and stores
// nothing new.
func TestCopyUploadsCopiesOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	shot, err := s.StoreUpload(ctx, "shot.png", "image/png", "eric", []byte("png bytes"))
	if err != nil {
		t.Fatal(err)
	}
	notes, err := s.StoreUpload(ctx, "notes.txt", "text/plain", "eric", []byte("notes"))
	if err != nil {
		t.Fatal(err)
	}
	task := uploadTaskRow(t, s, uploadTask)
	got, err := s.CopyUploads(ctx, task, []int64{notes.ID, shot.ID})
	if err != nil || len(got) != 2 {
		t.Fatalf("CopyUploads = %+v, %v", got, err)
	}
	want := []store.StoredAttachment{
		{ID: got[0].ID, UploadID: notes.ID, FileName: "notes.txt", ContentType: "text/plain", Size: 5, CreatedAt: got[0].CreatedAt,
			Author: "eric", Bytes: 5},
		{ID: got[1].ID, UploadID: shot.ID, FileName: "shot.png", ContentType: "image/png", Size: 9, CreatedAt: got[1].CreatedAt,
			Author: "eric", Bytes: 9},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copied %+v, want %+v", got, want)
	}
	again, err := s.CopyUploads(ctx, task, []int64{shot.ID})
	if err != nil || !reflect.DeepEqual(again, want[1:]) {
		t.Fatalf("second CopyUploads = %+v, %v; want %+v", again, err, want[1:])
	}
	if list, err := s.TaskAttachments(ctx, task); err != nil || len(list) != 2 || list[1].UploadID != shot.ID {
		t.Fatalf("TaskAttachments = %+v, %v; want the two copies, naming their uploads", list, err)
	}
	if _, data := content(t, s, got[1].ID); string(data) != "png bytes" {
		t.Fatalf("content %q", data)
	}
	var sum []byte
	var upload int64
	storetest.QueryRow(t, dbURL, `SELECT sha256, upload_id FROM task_attachments WHERE id = $1`,
		[]any{got[1].ID}, &sum, &upload)
	if wantSum := sha256.Sum256([]byte("png bytes")); !bytes.Equal(sum, wantSum[:]) || upload != shot.ID {
		t.Fatalf("sha256 %x, upload %d", sum, upload)
	}
	if copied, err := s.UploadsCopied(ctx, task, []int64{shot.ID, notes.ID}); err != nil || !copied {
		t.Fatalf("UploadsCopied = %v, %v; want true", copied, err)
	}
	later, err := s.StoreUpload(ctx, "later.png", "image/png", "eric", []byte("later"))
	if err != nil {
		t.Fatal(err)
	}
	if copied, err := s.UploadsCopied(ctx, task, []int64{shot.ID, later.ID}); err != nil || copied {
		t.Fatalf("UploadsCopied with one of two copied = %v, %v; want false", copied, err)
	}
}

// TestCopyUploadsRefusals: a task without a row, an unknown upload and
// an upload copied into another task copy nothing, not even the uploads
// before them in the list.
func TestCopyUploadsRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	u, err := s.StoreUpload(ctx, "shot.png", "image/png", "", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.StoreUpload(ctx, "other.png", "image/png", "", []byte("other"))
	if err != nil {
		t.Fatal(err)
	}
	task, elsewhere := uploadTaskRow(t, s, uploadTask), uploadTaskRow(t, s, uploadTask+1)
	if _, err := s.CopyUploads(ctx, elsewhere, []int64{other.ID}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		task    int64
		uploads []int64
		want    error
	}{
		"no task row":    {elsewhere + 100, []int64{u.ID}, store.ErrUploadTask},
		"unknown":        {task, []int64{u.ID, other.ID + 100}, store.ErrNoUpload},
		"another task's": {task, []int64{u.ID, other.ID}, store.ErrUploadElsewhere},
	} {
		if _, err := s.CopyUploads(ctx, c.task, c.uploads); !errors.Is(err, c.want) {
			t.Errorf("%s: CopyUploads = %v, want %v", name, err, c.want)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 1 {
		t.Fatalf("%d attachments, want only the other task's", n)
	}
	if copied, err := s.UploadsCopied(ctx, task, []int64{u.ID}); err != nil || copied {
		t.Fatalf("UploadsCopied = %v, %v; want false", copied, err)
	}
}

// TestCopyUploadsUnarchivedRefusesAnArchivedTask: an archived task takes
// no upload from CopyUploadsUnarchived, and does from CopyUploads (the
// worker's copy for a task it created); an unarchived one takes it.
func TestCopyUploadsUnarchivedRefusesAnArchivedTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	u, err := s.StoreUpload(ctx, "shot.png", "image/png", "", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	task := uploadTaskRow(t, s, uploadTask)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, task)
	if got, err := s.CopyUploadsUnarchived(ctx, task, []int64{u.ID}); !errors.Is(err, store.ErrUploadArchived) {
		t.Fatalf("CopyUploadsUnarchived = %+v, %v; want %v", got, err, store.ErrUploadArchived)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 0 {
		t.Fatalf("%d attachments, want none", n)
	}
	if got, err := s.CopyUploads(ctx, task, []int64{u.ID}); err != nil || len(got) != 1 {
		t.Fatalf("CopyUploads = %+v, %v; want the copy", got, err)
	}
	second, err := s.StoreUpload(ctx, "second.png", "image/png", "", []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = NULL WHERE id = $1`, task)
	if got, err := s.CopyUploadsUnarchived(ctx, task, []int64{second.ID}); err != nil || len(got) != 1 {
		t.Fatalf("CopyUploadsUnarchived = %+v, %v; want the copy", got, err)
	}
	if _, err := s.CopyUploadsUnarchived(ctx, task+100, []int64{second.ID}); !errors.Is(err, store.ErrUploadTask) {
		t.Fatalf("CopyUploadsUnarchived without a row = %v, want %v", err, store.ErrUploadTask)
	}
}

// TestStoreTaskUploadAttachesTheImage: the upload is stored, chunked,
// and is task's attachment at once, naming the upload, content, type and
// author included.
func TestStoreTaskUploadAttachesTheImage(t *testing.T) {
	s, dbURL := storetest.Open(t)
	task := uploadTaskRow(t, s, uploadTask)
	data := append(bytes.Repeat([]byte("p"), store.AttachmentChunkBytes), bytes.Repeat([]byte("x"), shortChunkTail)...)
	u, a, err := s.StoreTaskUpload(ctx, task, "mock.png", "image/png", "claude-opus", data)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID <= 0 || u.FileName != "mock.png" || u.ContentType != "image/png" || u.Bytes != int64(len(data)) ||
		u.Author != "claude-opus" {
		t.Fatalf("upload %+v", u)
	}
	want := store.StoredAttachment{ID: a.ID, UploadID: u.ID, FileName: "mock.png", ContentType: "image/png",
		Size: int64(len(data)), CreatedAt: a.CreatedAt, Author: "claude-opus", Bytes: int64(len(data))}
	if a != want {
		t.Fatalf("attachment %+v, want %+v", a, want)
	}
	if list, err := s.TaskAttachments(ctx, task); err != nil || len(list) != 1 || list[0] != want {
		t.Fatalf("TaskAttachments = %+v, %v; want %+v", list, err, want)
	}
	if _, got := content(t, s, a.ID); !bytes.Equal(got, data) {
		t.Fatalf("content %d bytes, want %d", len(got), len(data))
	}
	if n := count(t, dbURL, `SELECT count(*) FROM upload_chunks WHERE upload_id = $1`, u.ID); n != 2 {
		t.Fatalf("%d upload chunks, want 2", n)
	}
}

// TestStoreTaskUploadRefusals: a bad upload, a task without a row and an
// archived task store nothing, neither upload nor attachment.
func TestStoreTaskUploadRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	task, archived := uploadTaskRow(t, s, uploadTask), uploadTaskRow(t, s, uploadTask+1)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, archived)
	for name, c := range map[string]struct {
		task    int64
		name    string
		content []byte
		want    error
	}{
		"no name":       {task, "", []byte("x"), store.ErrBadUpload},
		"too much data": {task, "a.png", make([]byte, store.MaxUploadBytes+1), store.ErrBadUpload},
		"no task row":   {task + 100, "a.png", []byte("x"), store.ErrUploadTask},
		"archived":      {archived, "a.png", []byte("x"), store.ErrUploadArchived},
	} {
		if _, _, err := s.StoreTaskUpload(ctx, c.task, c.name, "image/png", "codex", c.content); !errors.Is(err, c.want) {
			t.Errorf("%s: StoreTaskUpload = %v, want %v", name, err, c.want)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM uploads`); n != 0 {
		t.Fatalf("%d uploads stored", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 0 {
		t.Fatalf("%d attachments stored", n)
	}
}

// TestUploadGrants: the web role stores and reads uploads, never changes
// or deletes them, and copies them into an existing task's attachments;
// the worker reads them, stores an agent's image into its task's
// attachments and copies them into a task's attachments, and neither
// changes nor deletes one.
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
	u, err := webStore.StoreUpload(ctx, "shot.png", "image/png", "eric", []byte("png"))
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
	if _, err := ws.SeedTasks(ctx, []store.TaskRow{taskRow(uploadTask, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if _, data, err := ws.UploadContent(ctx, u.ID); err != nil || string(data) != "png" {
		t.Fatalf("worker UploadContent = %q, %v", data, err)
	}
	if _, err := ws.CopyUploads(ctx, uploadTask, []int64{u.ID}); err != nil {
		t.Fatalf("worker CopyUploads: %v", err)
	}
	if copied, err := ws.UploadsCopied(ctx, uploadTask, []int64{u.ID}); err != nil || !copied {
		t.Fatalf("worker UploadsCopied = %v, %v", copied, err)
	}
	if _, a, err := ws.StoreTaskUpload(ctx, uploadTask, "mock.svg", "image/svg+xml", "claude-opus",
		[]byte("<svg/>")); err != nil || a.ID <= 0 {
		t.Fatalf("worker StoreTaskUpload = %+v, %v", a, err)
	}
	second, err := webStore.StoreUpload(ctx, "second.png", "image/png", "eric", []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := webStore.CopyUploadsUnarchived(ctx, uploadTask, []int64{second.ID}); err != nil || len(got) != 1 {
		t.Fatalf("web CopyUploadsUnarchived = %+v, %v", got, err)
	}
	deniedAs(t, dbURL, web, `UPDATE uploads SET file_name = 'x'`, `DELETE FROM upload_chunks`, `DELETE FROM uploads`,
		`UPDATE task_attachments SET author = 'x'`, `DELETE FROM task_attachment_chunks`,
		`INSERT INTO task_attachments (upload_id, task_id, file_name, content_type, size, created_at, imported_at, bytes, sha256)
			VALUES (1, 1, 'a', '', 1, now(), now(), 1, sha256('a'))`)
	deniedAs(t, dbURL, worker, `UPDATE uploads SET file_name = 'x'`, `DELETE FROM upload_chunks`,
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
