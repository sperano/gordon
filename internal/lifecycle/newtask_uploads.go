package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// Uploads are the files the owner attached to a new task in the web app
// (*store.Store): copied into the created task's attachments in Gordon,
// never attached in Vikunja.
type Uploads interface {
	CopyUploads(ctx context.Context, task int64, uploads []int64) ([]store.StoredAttachment, error)
	UploadsCopied(ctx context.Context, task int64, uploads []int64) (bool, error)
}

// errNoUploads is a create-task with attachments and no upload store.
var errNoUploads = errors.New("no upload store")

// uploadsStored reports every upload of spec copied into the attachments
// of the created task id (Gordon-only: its task key is its Gordon id).
func (e *Executor) uploadsStored(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	if len(spec.Attachments) == 0 {
		return true, nil
	}
	if e.Uploads == nil {
		return false, worker.Permanent(errNoUploads)
	}
	return e.Uploads.UploadsCopied(ctx, id, spec.Attachments)
}

// storeUploads copies each upload of spec into the attachments of the
// created task id (Gordon-only: its task key is its Gordon id). An
// upload gone or another task's is Permanent.
func (e *Executor) storeUploads(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	if len(spec.Attachments) == 0 {
		return nil
	}
	if e.Uploads == nil {
		return worker.Permanent(errNoUploads)
	}
	_, err := e.Uploads.CopyUploads(ctx, id, spec.Attachments)
	if errors.Is(err, store.ErrNoUpload) || errors.Is(err, store.ErrUploadElsewhere) {
		return worker.Permanent(err)
	}
	if err != nil {
		return fmt.Errorf("storing the uploads: %w", err)
	}
	return nil
}
