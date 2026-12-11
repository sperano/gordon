package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// copyWrite is the fake Vikunja's write a copy of uploads records, so
// the tests see it among the other writes, in order.
const copyWrite = "COPY uploads"

// fakeUploadStore holds uploads 7 and 9; copied maps an upload copied
// to the Gordon task it was copied into, the store's idempotence and
// refusals included.
type fakeUploadStore struct {
	f       *fakeVikunja
	uploads map[int64]bool
	copied  map[int64]int64
	// order is the uploads copied, in order.
	order []int64
	// failCopy fails every copy.
	failCopy error
}

func newUploadStore(f *fakeVikunja) *fakeUploadStore {
	return &fakeUploadStore{f: f, uploads: map[int64]bool{7: true, 9: true}, copied: map[int64]int64{}}
}

func (s *fakeUploadStore) CopyUploads(_ context.Context, task int64, uploads []int64) ([]store.StoredAttachment, error) {
	if s.failCopy != nil {
		return nil, s.failCopy
	}
	for _, id := range uploads {
		switch other, ok := s.copied[id]; {
		case !s.uploads[id]:
			return nil, fmt.Errorf("upload %d: %w", id, store.ErrNoUpload)
		case ok && other != task:
			return nil, fmt.Errorf("upload %d: %w %d", id, store.ErrUploadElsewhere, other)
		}
	}
	s.f.writes = append(s.f.writes, fmt.Sprintf("%s %v to %d", copyWrite, uploads, task))
	for _, id := range uploads {
		if _, ok := s.copied[id]; !ok {
			s.copied[id] = task
			s.order = append(s.order, id)
		}
	}
	return nil, nil
}

func (s *fakeUploadStore) UploadsCopied(_ context.Context, task int64, uploads []int64) (bool, error) {
	return !slices.ContainsFunc(uploads, func(id int64) bool { return s.copied[id] != task }), nil
}

// uploadWorld is typedWorld with the upload store, and a spec started at
// once with uploads 9 then 7.
func uploadWorld(t *testing.T) (*fakeVikunja, *Executor, *fakeUploadStore, *fakeStarts, route.NewTaskSpec) {
	t.Helper()
	f, ex, _, starts := typedWorld(t)
	uploads := newUploadStore(f)
	ex.Uploads = uploads
	spec := typedSpec()
	spec.Then, spec.Attachments = route.ThenStart, []int64{9, 7}
	return f, ex, uploads, starts, spec
}

// gordonID is the Gordon id newTaskRows gives Vikunja task id's row.
func gordonID(id int64) int64 { return id + 1000 }

// TestCreateTaskCopiesItsUploads: the uploads are copied into the
// created task's attachments in Gordon, in order, before the first
// message is queued, and never attached in Vikunja; a second run copies
// nothing new.
func TestCreateTaskCopiesItsUploads(t *testing.T) {
	f, ex, uploads, starts, spec := uploadWorld(t)
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	task := createdTask(t, f)
	if want := map[int64]int64{9: gordonID(task.ID), 7: gordonID(task.ID)}; !reflect.DeepEqual(uploads.copied, want) ||
		!reflect.DeepEqual(uploads.order, []int64{9, 7}) {
		t.Fatalf("copied %v in order %v, want 9 then 7 into %d", uploads.copied, uploads.order, gordonID(task.ID))
	}
	if i := indexOf(f.writes, fmt.Sprintf("PUT /tasks/%d/attachments", task.ID)); i >= 0 {
		t.Fatalf("writes %q: want nothing attached in Vikunja", f.writes)
	}
	copied := indexOf(f.writes, copyWrite)
	if queued := indexOf(f.writes, startQueuedWrite); copied < 0 || queued < copied || len(starts.queued) != 1 {
		t.Fatalf("writes %q: want the copy before the first message", f.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(uploads.order) != 2 || len(starts.queued) != 1 {
		t.Fatalf("second Execute: %v, copied %v, queued %d; want nothing new", err, uploads.order, len(starts.queued))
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

// TestCreateTaskNotAppliedBeforeItsUploadsAreCopied: a stamped task
// whose uploads are not copied yet is not applied; once they are, it is
// (its first message queued).
func TestCreateTaskNotAppliedBeforeItsUploadsAreCopied(t *testing.T) {
	_, ex, uploads, starts, spec := uploadWorld(t)
	uploads.failCopy = errors.New("db down")
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err == nil || worker.IsPermanent(err) {
		t.Fatalf("Execute = %v, want a transient failure", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
	uploads.failCopy = nil
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied || len(starts.queued) != 1 {
		t.Fatalf("Recover = %v, %v, queued %d; want applied with the first message", applied, err, len(starts.queued))
	}
}

// TestCreateTaskUploadFailures: an upload gone from the store, one
// copied into another task and a missing store are permanent and queue
// nothing, but leave the created task stamped and recorded in its
// parent's thread; a copy that fails, or a task without a row to copy
// into, is retried with the branch not recorded yet. Once the cause is
// gone, the retry copies each upload once, records the branch and queues
// the first message.
func TestCreateTaskUploadFailures(t *testing.T) {
	cases := map[string]struct {
		edit      func(*Executor, *fakeUploadStore, *route.NewTaskSpec)
		permanent bool
		// retried: the action is run again with the cause gone.
		retried bool
		want    string
		// stamped and branched: the row is stamped, the branch recorded.
		stamped, branched bool
	}{
		"upload gone": {func(_ *Executor, u *fakeUploadStore, _ *route.NewTaskSpec) { delete(u.uploads, 9) },
			true, false, "upload 9: no such upload", true, true},
		"upload another task's": {func(_ *Executor, u *fakeUploadStore, _ *route.NewTaskSpec) { u.copied[7] = 5 },
			true, false, "upload 7: upload attached to another task 5", true, true},
		"no upload store": {func(ex *Executor, _ *fakeUploadStore, _ *route.NewTaskSpec) { ex.Uploads = nil },
			true, false, errNoUploads.Error(), true, true},
		"copy fails": {func(_ *Executor, u *fakeUploadStore, _ *route.NewTaskSpec) { u.failCopy = errors.New("db down") },
			false, true, "storing the uploads: db down", true, false},
		"no row yet": {func(_ *Executor, _ *fakeUploadStore, spec *route.NewTaskSpec) { spec.Project = "" },
			false, true, "task 1001 has no row yet: upload's task has no row", false, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex, uploads, starts, spec := uploadWorld(t)
			branches := &fakeBranches{}
			ex.Branches, spec.Branch = branches, 40
			sent := spec
			c.edit(ex, uploads, &sent)
			err := ex.Execute(ctx, specAction(t, sent))
			if err == nil || worker.IsPermanent(err) != c.permanent || !strings.HasSuffix(err.Error(), c.want) {
				t.Fatalf("Execute = %v, want permanent %v ending %q", err, c.permanent, c.want)
			}
			if len(starts.queued) != 0 {
				t.Fatalf("queued %+v, want nothing", starts.queued)
			}
			task := createdTask(t, f)
			assertStamped(t, ex.NewTasks.(*newTaskRows).stamped, task.ID, c.stamped)
			assertBranched(t, branches.recorded, task.ID, c.branched)
			if c.retried {
				assertRetrySucceeds(t, f, ex, uploads, starts, branches, spec)
			}
		})
	}
}

// assertRetrySucceeds clears the injected copy failure and runs the
// action again: each upload is copied once, the row stamped and the
// branch recorded once, and the first message queued once.
func assertRetrySucceeds(t *testing.T, f *fakeVikunja, ex *Executor, uploads *fakeUploadStore,
	starts *fakeStarts, branches *fakeBranches, spec route.NewTaskSpec) {
	t.Helper()
	uploads.failCopy = nil
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatalf("retried Execute = %v", err)
	}
	task := createdTask(t, f)
	if !reflect.DeepEqual(uploads.order, []int64{9, 7}) || uploads.copied[9] != gordonID(task.ID) {
		t.Fatalf("copied %v into %v, want 9 then 7 once each into %d", uploads.order, uploads.copied, gordonID(task.ID))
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
	createdTask(t, f)
	if len(starts.queued) != 1 {
		t.Fatalf("queued %d, want the first message", len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
}

// TestCreateTaskCopiesTheUploadsOfADoneTask: a task created done is not
// applied until its uploads are copied, even though it gets no first
// message; once they are, it is, and nothing is queued.
func TestCreateTaskCopiesTheUploadsOfADoneTask(t *testing.T) {
	f, ex, uploads, starts, _ := uploadWorld(t)
	ex.Branches = &fakeBranches{}
	spec := branchSpec()
	spec.Then, spec.Attachments = route.ThenStart, []int64{9}
	f.put(Task{ID: 50, ProjectID: 3, Title: spec.Title, CreatedBy: User{Username: gordon}, Done: true,
		Description: "<p>Do it.</p>\n" + newTaskMarkLine})
	a := specAction(t, spec)
	uploads.failCopy = errors.New("db down")
	if err := ex.createNewTask(ctx, a); err == nil || !strings.HasSuffix(err.Error(), "storing the uploads: db down") {
		t.Fatalf("createNewTask with the copy failing = %v, want the copy's error", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover with the upload not copied = %v, %v, want not applied", applied, err)
	}
	uploads.failCopy = nil
	if err := ex.createNewTask(ctx, a); err != nil {
		t.Fatalf("createNewTask = %v", err)
	}
	if want := map[int64]int64{9: gordonID(50)}; !reflect.DeepEqual(uploads.copied, want) {
		t.Fatalf("copied %v, want %v", uploads.copied, want)
	}
	if len(starts.queued) != 0 {
		t.Fatalf("queued %+v, want no first message", starts.queued)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}
