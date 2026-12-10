package graph

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// UploadStore copies uploads into an existing task's attachments (the
// web role's rights on task_attachments).
type UploadStore interface {
	// CopyUploads copies uploads into Gordon task task's attachments, in
	// order, all or none: store.ErrNoUpload, store.ErrUploadElsewhere and
	// store.ErrUploadTask refuse them.
	CopyUploads(ctx context.Context, task int64, uploads []int64) ([]store.StoredAttachment, error)
}

// Refusals of attachUploads.
var (
	// ErrBadUploads is a list of uploads that is empty, too long or names
	// one twice.
	ErrBadUploads = fmt.Errorf("uploads must be 1 to %d upload ids, each once", event.MaxNewTaskAttachments)
	// ErrTaskArchived is a change to an archived task.
	ErrTaskArchived = errors.New("the task is archived: it takes no change")
	// ErrNoUpload is an upload id with no stored upload.
	ErrNoUpload = errors.New("no such upload")
	// ErrUploadElsewhere is an upload attached to another task.
	ErrUploadElsewhere = errors.New("an upload is attached to another task already")
)

// attachUploads copies uploads into Gordon task id's attachments and
// answers them as stored.
func (r *Resolver) attachUploads(ctx context.Context, id ID, uploads []ID) ([]Attachment, error) {
	if len(uploads) == 0 || len(uploads) > event.MaxNewTaskAttachments {
		return nil, ErrBadUploads
	}
	ids := make([]int64, len(uploads))
	for i, u := range uploads {
		if ids[i] = int64(u); slices.Contains(ids[:i], ids[i]) {
			return nil, ErrBadUploads
		}
	}
	v, err := r.Store.TaskView(ctx, int64(id))
	switch {
	case errors.Is(err, store.ErrNoTask):
		return nil, ErrNoTask
	case err != nil:
		return nil, err
	case v.Archived:
		return nil, ErrTaskArchived
	}
	list, err := r.Store.CopyUploads(ctx, int64(id), ids)
	switch {
	case errors.Is(err, store.ErrNoUpload):
		return nil, ErrNoUpload
	case errors.Is(err, store.ErrUploadElsewhere):
		return nil, ErrUploadElsewhere
	case errors.Is(err, store.ErrUploadTask):
		return nil, ErrNoTask
	case err != nil:
		return nil, err
	}
	out := make([]Attachment, len(list))
	for i, a := range list {
		out[i] = AttachmentOf(a)
	}
	return out, nil
}
