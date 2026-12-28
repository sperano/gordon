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

// CopyAttachments implements Uploads as store.CopyAttachments does: a
// source without content refuses the whole copy, and one copied into
// task already is copied once.
func (s *fakeUploadStore) CopyAttachments(_ context.Context, task int64, attachments []int64) ([]store.StoredAttachment, error) {
	if s.failAttach != nil {
		return nil, s.failAttach
	}
	for _, id := range attachments {
		if !s.sources[id] {
			return nil, fmt.Errorf("attachment %d: %w", id, store.ErrNoAttachment)
		}
	}
	if s.starts != nil {
		s.queuedAtCopy = append(s.queuedAtCopy, len(s.starts.queued))
	}
	for _, id := range attachments {
		if !s.copies[[2]int64{task, id}] {
			s.copies[[2]int64{task, id}] = true
			s.copyOrder = append(s.copyOrder, id)
		}
	}
	return nil, nil
}

func (s *fakeUploadStore) AttachmentsCopied(_ context.Context, task int64, attachments []int64) (bool, error) {
	return !slices.ContainsFunc(attachments, func(id int64) bool { return !s.copies[[2]int64{task, id}] }), nil
}

// copyWorld is uploadWorld whose spec copies attachments 71 then 70 and
// uploads nothing.
func copyWorld(t *testing.T) (*fakeGordon, *Executor, *fakeUploadStore, *fakeStarts, route.NewTaskSpec) {
	t.Helper()
	g, ex, uploads, starts, spec := uploadWorld(t)
	spec.Attachments, spec.CopyAttachments = nil, []int64{71, 70}
	return g, ex, uploads, starts, spec
}

// TestCreateTaskCopiesItsAttachments: the attachments are copied into
// the created task, by its Gordon id, in order, before the first message
// is queued; a second run copies nothing new.
func TestCreateTaskCopiesItsAttachments(t *testing.T) {
	g, ex, uploads, starts, spec := copyWorld(t)
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	want := map[[2]int64]bool{{id, 71}: true, {id, 70}: true}
	if !reflect.DeepEqual(uploads.copies, want) || !reflect.DeepEqual(uploads.copyOrder, []int64{71, 70}) {
		t.Fatalf("copies %v in order %v, want 71 then 70 into %d", uploads.copies, uploads.copyOrder, id)
	}
	if !reflect.DeepEqual(uploads.queuedAtCopy, []int{0}) || len(starts.queued) != 1 {
		t.Fatalf("queued at the copy %v, after %d; want the copy before the first message", uploads.queuedAtCopy,
			len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(uploads.copyOrder) != 2 || len(starts.queued) != 1 {
		t.Fatalf("second Execute: %v, copied %v, queued %d; want nothing new", err, uploads.copyOrder, len(starts.queued))
	}
}

// TestCreateTaskNotAppliedBeforeItsAttachmentsAreCopied: a created task
// whose uploads are copied but whose attachments are not yet is not
// applied, and its failed copy is retried; once they are copied, it is.
func TestCreateTaskNotAppliedBeforeItsAttachmentsAreCopied(t *testing.T) {
	_, ex, uploads, starts, spec := copyWorld(t)
	spec.Attachments = []int64{9}
	uploads.failAttach = errors.New("db down")
	a := specAction(t, spec)
	err := ex.Execute(ctx, a)
	if err == nil || outcome.IsPermanent(err) || !strings.HasSuffix(err.Error(), "copying the attachments: db down") {
		t.Fatalf("Execute = %v, want the copy's transient failure", err)
	}
	if !reflect.DeepEqual(uploads.order, []int64{9}) || len(starts.queued) != 0 {
		t.Fatalf("uploads %v, queued %d; want upload 9 copied and nothing queued", uploads.order, len(starts.queued))
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
	uploads.failAttach = nil
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied || len(starts.queued) != 1 {
		t.Fatalf("Recover = %v, %v, queued %d; want applied with the first message", applied, err, len(starts.queued))
	}
}

// TestCreateTaskAttachmentCopyRefusals: an attachment gone (or without
// content) and a missing store are permanent and queue no first
// message.
func TestCreateTaskAttachmentCopyRefusals(t *testing.T) {
	cases := map[string]struct {
		edit func(*Executor, *fakeUploadStore)
		want string
	}{
		"attachment gone": {func(_ *Executor, u *fakeUploadStore) { delete(u.sources, 70) },
			"attachment 70: no such attachment"},
		"no upload store": {func(ex *Executor, _ *fakeUploadStore) { ex.Uploads = nil }, errNoUploads.Error()},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			g, ex, uploads, starts, spec := copyWorld(t)
			c.edit(ex, uploads)
			err := ex.Execute(ctx, specAction(t, spec))
			if err == nil || !outcome.IsPermanent(err) || !strings.HasSuffix(err.Error(), c.want) {
				t.Fatalf("Execute = %v, want permanent ending %q", err, c.want)
			}
			onlyCreated(t, g)
			if len(starts.queued) != 0 || len(uploads.copyOrder) != 0 {
				t.Fatalf("queued %+v, copied %v; want nothing", starts.queued, uploads.copyOrder)
			}
		})
	}
}
