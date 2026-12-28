package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakeUploadStore holds uploads 7 and 9; copied maps an upload copied
// to the Gordon task it was copied into, the store's idempotence and
// refusals included. queuedAtCopy is how many first messages were
// queued at each copy.
type fakeUploadStore struct {
	g            *fakeGordon
	starts       *fakeStarts
	queuedAtCopy []int
	uploads      map[int64]bool
	copied       map[int64]int64
	// order is the uploads copied, in order.
	order []int64
	// failCopy fails every copy.
	failCopy error
	// sources are the attachments with stored content CopyAttachments
	// copies (70 and 71); copies maps each copy, by its task and source,
	// and copyOrder lists them in order; failAttach fails every
	// attachment copy.
	sources    map[int64]bool
	copies     map[[2]int64]bool
	copyOrder  []int64
	failAttach error
}

func newUploadStore(g *fakeGordon) *fakeUploadStore {
	return &fakeUploadStore{g: g, uploads: map[int64]bool{7: true, 9: true}, copied: map[int64]int64{},
		sources: map[int64]bool{70: true, 71: true}, copies: map[[2]int64]bool{}}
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
	if s.starts != nil {
		s.queuedAtCopy = append(s.queuedAtCopy, len(s.starts.queued))
	}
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
func uploadWorld(t *testing.T) (*fakeGordon, *Executor, *fakeUploadStore, *fakeStarts, route.NewTaskSpec) {
	t.Helper()
	_, ex, g, starts := typedWorld(t)
	uploads := newUploadStore(g)
	uploads.starts = starts
	ex.Uploads = uploads
	spec := typedSpec()
	spec.Then, spec.Attachments = route.ThenStart, []int64{9, 7}
	return g, ex, uploads, starts, spec
}

// TestCreateTaskCopiesItsUploads: the uploads are copied into the
// created task's attachments, by its Gordon id, in order, before the
// first message is queued; a second run copies nothing new.
func TestCreateTaskCopiesItsUploads(t *testing.T) {
	g, ex, uploads, starts, spec := uploadWorld(t)
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	if want := map[int64]int64{9: id, 7: id}; !reflect.DeepEqual(uploads.copied, want) ||
		!reflect.DeepEqual(uploads.order, []int64{9, 7}) {
		t.Fatalf("copied %v in order %v, want 9 then 7 into %d", uploads.copied, uploads.order, id)
	}
	if len(uploads.queuedAtCopy) != 1 || uploads.queuedAtCopy[0] != 0 || len(starts.queued) != 1 {
		t.Fatalf("queued at the copy %v, after %d; want the copy before the first message", uploads.queuedAtCopy,
			len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(uploads.order) != 2 || len(starts.queued) != 1 {
		t.Fatalf("second Execute: %v, copied %v, queued %d; want nothing new", err, uploads.order, len(starts.queued))
	}
}

// TestCreateTaskNotAppliedBeforeItsUploadsAreCopied: a created task
// whose uploads are not copied yet is not applied; once they are, it is
// (its first message queued).
func TestCreateTaskNotAppliedBeforeItsUploadsAreCopied(t *testing.T) {
	_, ex, uploads, starts, spec := uploadWorld(t)
	uploads.failCopy = errors.New("db down")
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err == nil || outcome.IsPermanent(err) {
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
// nothing, but leave the created task recorded in its parent's thread; a
// copy that fails is retried with the branch not recorded yet, and once
// the cause is gone the retry copies each upload once, records the
// branch and queues the first message.
func TestCreateTaskUploadFailures(t *testing.T) {
	cases := map[string]struct {
		edit      func(*Executor, *fakeUploadStore)
		permanent bool
		want      string
	}{
		"upload gone": {func(_ *Executor, u *fakeUploadStore) { delete(u.uploads, 9) }, true,
			"upload 9: no such upload"},
		"upload another task's": {func(_ *Executor, u *fakeUploadStore) { u.copied[7] = 5 }, true,
			"upload 7: upload attached to another task 5"},
		"no upload store": {func(ex *Executor, _ *fakeUploadStore) { ex.Uploads = nil }, true, errNoUploads.Error()},
		"copy fails":      {func(_ *Executor, u *fakeUploadStore) { u.failCopy = errors.New("db down") }, false, "storing the uploads: db down"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			g, ex, uploads, starts, spec := uploadWorld(t)
			branches := &fakeBranches{}
			ex.Branches, spec.Branch = branches, 40
			c.edit(ex, uploads)
			err := ex.Execute(ctx, specAction(t, spec))
			if err == nil || outcome.IsPermanent(err) != c.permanent || !strings.HasSuffix(err.Error(), c.want) {
				t.Fatalf("Execute = %v, want permanent %v ending %q", err, c.permanent, c.want)
			}
			if len(starts.queued) != 0 {
				t.Fatalf("queued %+v, want nothing", starts.queued)
			}
			id := onlyCreated(t, g)
			if wantBranch := c.permanent; (len(branches.recorded) == 1) != wantBranch {
				t.Fatalf("recorded %+v, want the branch %v", branches.recorded, wantBranch)
			}
			if c.permanent {
				return
			}
			uploads.failCopy = nil
			if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
				t.Fatalf("retried Execute = %v", err)
			}
			if !reflect.DeepEqual(uploads.order, []int64{9, 7}) || uploads.copied[9] != id || len(starts.queued) != 1 ||
				!reflect.DeepEqual(branches.recorded, branched(id)) {
				t.Fatalf("copied %v into %v, queued %d, recorded %+v", uploads.order, uploads.copied, len(starts.queued),
					branches.recorded)
			}
		})
	}
}

// TestCreateTaskWithoutUploadsNeedsNoStore: a task without attachments
// is created without an upload store.
func TestCreateTaskWithoutUploadsNeedsNoStore(t *testing.T) {
	g, ex, _, starts, spec := uploadWorld(t)
	ex.Uploads, spec.Attachments = nil, nil
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	onlyCreated(t, g)
	if len(starts.queued) != 1 {
		t.Fatalf("queued %d, want the first message", len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
}

// TestCreateTaskCopiesTheUploadsOfADoneTask: a task done before its
// setup is not applied until its uploads are copied, even though it gets
// no first message; once they are, it is, and nothing is queued.
func TestCreateTaskCopiesTheUploadsOfADoneTask(t *testing.T) {
	g, ex, uploads, starts, _ := uploadWorld(t)
	ex.Branches = &fakeBranches{}
	spec := branchSpec()
	spec.Then, spec.Attachments = route.ThenStart, []int64{9}
	id := g.add(gordonTask{createKey: NewTaskCreateKey(3, newTaskCmdKey), row: store.TaskRow{Status: store.StatusDone}})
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
	if want := map[int64]int64{9: id}; !reflect.DeepEqual(uploads.copied, want) || len(starts.queued) != 0 {
		t.Fatalf("copied %v, queued %v; want %v and nothing queued", uploads.copied, starts.keys(), want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}
