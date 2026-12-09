package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// fakeUploadStore holds uploads 7 (shot.png) and 9 (image.png); copied
// are the copies into Gordon's attachments, in order.
type fakeUploadStore struct {
	uploads map[int64]string
	copied  []store.UploadAttachment
	// failCopy fails every copy, failRead every read.
	failCopy, failRead error
}

func newUploadStore() *fakeUploadStore {
	return &fakeUploadStore{uploads: map[int64]string{7: "shot.png", 9: "image.png"}}
}

func (s *fakeUploadStore) UploadContent(_ context.Context, id int64) (store.Upload, []byte, error) {
	if s.failRead != nil {
		return store.Upload{}, nil, s.failRead
	}
	name, ok := s.uploads[id]
	if !ok {
		return store.Upload{}, nil, fmt.Errorf("upload %d: %w", id, store.ErrNoUpload)
	}
	content := "content of " + name
	return store.Upload{ID: id, FileName: name, ContentType: "image/png", Bytes: int64(len(content))}, []byte(content), nil
}

func (s *fakeUploadStore) AttachUpload(_ context.Context, a store.UploadAttachment) error {
	if s.failCopy != nil {
		return s.failCopy
	}
	for _, c := range s.copied {
		if c.Attachment == a.Attachment {
			return nil
		}
	}
	s.copied = append(s.copied, a)
	return nil
}

func (s *fakeUploadStore) StoredAttachmentIDs(_ context.Context, ids []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	for _, c := range s.copied {
		for _, id := range ids {
			if c.Attachment == id {
				out[id] = 500 + id
			}
		}
	}
	return out, nil
}

// uploadWorld is typedWorld with the upload store, and a spec started at
// once with uploads 9 then 7.
func uploadWorld(t *testing.T) (*fakeVikunja, *Executor, *fakeUploadStore, *fakeStarts, route.NewTaskSpec) {
	t.Helper()
	f, ex, _, starts := typedWorld(t)
	uploads := newUploadStore()
	ex.Uploads = uploads
	spec := typedSpec()
	spec.Then, spec.Attachments = route.ThenStart, []int64{9, 7}
	return f, ex, uploads, starts, spec
}

func attachmentNames(t Task) []string {
	var out []string
	for _, a := range t.Attachments {
		out = append(out, a.File.Name)
	}
	return out
}

// TestCreateTaskAttachesItsUploads: each upload is attached under its id
// and copied into Gordon's store, before the first message is queued; a
// second run writes nothing.
func TestCreateTaskAttachesItsUploads(t *testing.T) {
	f, ex, uploads, starts, spec := uploadWorld(t)
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	task := createdTask(t, f)
	if got := attachmentNames(task); !reflect.DeepEqual(got, []string{"9-image.png", "7-shot.png"}) {
		t.Fatalf("attachments %q, want 9-image.png then 7-shot.png", got)
	}
	first := task.Attachments[0]
	if got := f.files[first.ID]; got != (fakeFile{contentType: "image/png", content: "content of image.png"}) {
		t.Fatalf("attached %+v", got)
	}
	want := []store.UploadAttachment{
		{Upload: 9, Task: task.ID, Attachment: first.ID, FileName: "9-image.png", CreatedAt: fakeNow, Author: gordon},
		{Upload: 7, Task: task.ID, Attachment: task.Attachments[1].ID, FileName: "7-shot.png", CreatedAt: fakeNow, Author: gordon},
	}
	if !reflect.DeepEqual(uploads.copied, want) {
		t.Fatalf("copied %+v, want %+v", uploads.copied, want)
	}
	attached := indexOf(f.writes, fmt.Sprintf("PUT /tasks/%d/attachments", task.ID))
	if queued := indexOf(f.writes, startQueuedWrite); attached < 0 || queued < attached || len(starts.queued) != 1 {
		t.Fatalf("writes %q: want the attachments before the first message", f.writes)
	}
	writes := len(f.writes)
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.writes) != writes || len(uploads.copied) != 2 {
		t.Fatalf("second Execute: %v, writes %v, copies %d; want nothing new", err, f.writes[writes:], len(uploads.copied))
	}
}

// indexOf is the index of the first write starting with prefix, -1 for
// none.
func indexOf(writes []string, prefix string) int {
	for i, w := range writes {
		if strings.HasPrefix(w, prefix) {
			return i
		}
	}
	return -1
}

// TestCreateTaskRecoversALostAttachment: an upload whose answer was lost
// is found again by its id and not attached twice; until it is copied,
// the action is not applied.
func TestCreateTaskRecoversALostAttachment(t *testing.T) {
	f, ex, uploads, starts, spec := uploadWorld(t)
	f.failNext["PUT "+`^/tasks/(\d+)/attachments$`] = true
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("Execute = %v, want ambiguous", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
	if len(starts.queued) != 0 || len(uploads.copied) != 0 {
		t.Fatalf("queued %d, copied %d; want nothing before the attachments", len(starts.queued), len(uploads.copied))
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := attachmentNames(createdTask(t, f)); !reflect.DeepEqual(got, []string{"9-image.png", "7-shot.png"}) {
		t.Fatalf("attachments %q, want each once", got)
	}
	if len(uploads.copied) != 2 || len(starts.queued) != 1 {
		t.Fatalf("copied %d, queued %d; want 2 and the first message", len(uploads.copied), len(starts.queued))
	}
}

// TestCreateTaskUploadFailures: an upload Vikunja refuses, one gone from
// the store and a missing store are permanent and queue nothing, but
// leave the created task stamped and recorded in its parent's thread; a
// copy that fails is retried with the row stamped and the branch not
// recorded yet; a read that fails is retried with neither. Once a failed
// copy or read succeeds, the retry attaches each upload once, records the
// branch and queues the first message.
func TestCreateTaskUploadFailures(t *testing.T) {
	cases := map[string]struct {
		edit      func(*fakeVikunja, *Executor, *fakeUploadStore)
		permanent bool
		want      string
		// stamped and branched: the row is stamped, the branch recorded.
		stamped, branched bool
	}{
		"refused by Vikunja": {func(f *fakeVikunja, _ *Executor, _ *fakeUploadStore) { f.attachError = "file too large" },
			true, "vikunja attached 0 files of 9-image.png to task 1001: file too large", true, true},
		"refused without a reason": {func(f *fakeVikunja, _ *Executor, _ *fakeUploadStore) { f.attachNothing = true },
			true, "vikunja attached 0 files of 9-image.png to task 1001: no reason given", true, true},
		"upload gone": {func(_ *fakeVikunja, _ *Executor, u *fakeUploadStore) { delete(u.uploads, 9) },
			true, "upload 9: no such upload", true, true},
		"no upload store": {func(_ *fakeVikunja, ex *Executor, _ *fakeUploadStore) { ex.Uploads = nil },
			true, errNoUploads.Error(), true, true},
		"copy fails": {func(_ *fakeVikunja, _ *Executor, u *fakeUploadStore) { u.failCopy = errors.New("db down") },
			false, "storing upload 9: db down", true, false},
		"read fails": {func(_ *fakeVikunja, _ *Executor, u *fakeUploadStore) { u.failRead = errors.New("db down") },
			false, "reading upload 9: db down", false, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex, uploads, starts, spec := uploadWorld(t)
			branches := &fakeBranches{}
			ex.Branches, spec.Branch = branches, 40
			c.edit(f, ex, uploads)
			err := ex.Execute(ctx, specAction(t, spec))
			if err == nil || worker.IsPermanent(err) != c.permanent || !strings.HasSuffix(err.Error(), c.want) {
				t.Fatalf("Execute = %v, want permanent %v ending %q", err, c.permanent, c.want)
			}
			if len(starts.queued) != 0 {
				t.Fatalf("queued %+v, want nothing", starts.queued)
			}
			task := createdTask(t, f)
			assertStamped(t, ex.NewTasks.(*newTaskRows).stamped, task.ID, c.stamped)
			assertBranched(t, branches.recorded, task.ID, c.branched)
			if !c.permanent {
				assertRetrySucceeds(t, f, ex, uploads, starts, branches, spec)
			}
		})
	}
}

// assertRetrySucceeds clears the injected store failures and runs the
// action again: each upload is attached and copied once, the row stamped
// and the branch recorded once, and the first message queued once.
func assertRetrySucceeds(t *testing.T, f *fakeVikunja, ex *Executor, uploads *fakeUploadStore,
	starts *fakeStarts, branches *fakeBranches, spec route.NewTaskSpec) {
	t.Helper()
	uploads.failCopy, uploads.failRead = nil, nil
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatalf("retried Execute = %v", err)
	}
	task := createdTask(t, f)
	if got := attachmentNames(task); !reflect.DeepEqual(got, []string{"9-image.png", "7-shot.png"}) {
		t.Fatalf("attachments %q, want 9-image.png then 7-shot.png once each", got)
	}
	var copied []int64
	for _, c := range uploads.copied {
		copied = append(copied, c.Upload)
	}
	if !reflect.DeepEqual(copied, []int64{9, 7}) {
		t.Fatalf("copied uploads %v, want 9 then 7 once each", copied)
	}
	if len(starts.queued) != 1 {
		t.Fatalf("queued %+v, want the first message once", starts.queued)
	}
	assertStamped(t, ex.NewTasks.(*newTaskRows).stamped, task.ID, true)
	assertBranched(t, branches.recorded, task.ID, true)
}

// assertStamped checks that stamped is the row of task id once when
// want, and empty otherwise.
func assertStamped(t *testing.T, stamped []store.TaskRow, id int64, want bool) {
	t.Helper()
	if !want {
		if len(stamped) != 0 {
			t.Fatalf("stamped %+v, want nothing", stamped)
		}
		return
	}
	if len(stamped) != 1 || stamped[0].VikunjaID != id {
		t.Fatalf("stamped %+v, want task %d once", stamped, id)
	}
}

// assertBranched checks that recorded is the branch of task id in the
// thread of its parent, task 40, when want, and empty otherwise.
func assertBranched(t *testing.T, recorded []store.TranscriptEntry, id int64, want bool) {
	t.Helper()
	var wantRecorded []store.TranscriptEntry
	if want {
		wantRecorded = []store.TranscriptEntry{{TaskID: 40, Key: branchCmdKey + "/created", Source: store.SourceGordon,
			Kind: store.KindSubtaskEvent, Detail: "branched", Ref: "task/" + strconv.FormatInt(id+1000, 10), Body: "Fix the parser"}}
	}
	if !reflect.DeepEqual(recorded, wantRecorded) {
		t.Fatalf("recorded %+v, want %+v", recorded, wantRecorded)
	}
}

// TestCreateTaskWithoutUploadsNeedsNoStore: a task without attachments
// is created without an upload store.
func TestCreateTaskWithoutUploadsNeedsNoStore(t *testing.T) {
	f, ex, _, starts, spec := uploadWorld(t)
	ex.Uploads, spec.Attachments = nil, nil
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if task := createdTask(t, f); len(task.Attachments) != 0 || len(starts.queued) != 1 {
		t.Fatalf("task %+v, queued %d", task, len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
}

// TestCreateTaskAttachesAnOddFileName: a file name with a double quote,
// a backslash and a format character reaches Vikunja as it was given.
func TestCreateTaskAttachesAnOddFileName(t *testing.T) {
	f, ex, uploads, _, spec := uploadWorld(t)
	const odd = "a\"b\\c​.png"
	uploads.uploads[9] = odd
	spec.Attachments = []int64{9}
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatal(err)
	}
	if got := attachmentNames(createdTask(t, f)); !reflect.DeepEqual(got, []string{"9-" + odd}) {
		t.Fatalf("attachments %q, want %q", got, "9-"+odd)
	}
}
