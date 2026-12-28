package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Uploads are the files a new task starts with (*store.Store): the
// owner's web app uploads and the existing attachments an agent's
// create_task copies, stored into the created task's attachments in
// Gordon, nowhere else.
type Uploads interface {
	CopyUploads(ctx context.Context, task int64, uploads []int64) ([]store.StoredAttachment, error)
	UploadsCopied(ctx context.Context, task int64, uploads []int64) (bool, error)
	CopyAttachments(ctx context.Context, task int64, attachments []int64) ([]store.StoredAttachment, error)
	AttachmentsCopied(ctx context.Context, task int64, attachments []int64) (bool, error)
}

// errNoUploads is a create-task with attachments and no upload store.
var errNoUploads = errors.New("no upload store")

// uploadsStored reports every upload and copied attachment of spec
// stored into the attachments of the created task id.
func (e *Executor) uploadsStored(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	if len(spec.Attachments) == 0 && len(spec.CopyAttachments) == 0 {
		return true, nil
	}
	if e.Uploads == nil {
		return false, outcome.Permanent(errNoUploads)
	}
	if len(spec.Attachments) > 0 {
		if copied, err := e.Uploads.UploadsCopied(ctx, id, spec.Attachments); err != nil || !copied {
			return false, err
		}
	}
	if len(spec.CopyAttachments) == 0 {
		return true, nil
	}
	return e.Uploads.AttachmentsCopied(ctx, id, spec.CopyAttachments)
}

// storeUploads copies each upload, then each copied attachment, of spec
// into the attachments of the created task id. An upload gone or
// another task's, or an attachment gone or without content, is
// Permanent.
func (e *Executor) storeUploads(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	if len(spec.Attachments) == 0 && len(spec.CopyAttachments) == 0 {
		return nil
	}
	if e.Uploads == nil {
		return outcome.Permanent(errNoUploads)
	}
	if len(spec.Attachments) > 0 {
		_, err := e.Uploads.CopyUploads(ctx, id, spec.Attachments)
		if errors.Is(err, store.ErrNoUpload) || errors.Is(err, store.ErrUploadElsewhere) {
			return outcome.Permanent(err)
		}
		if err != nil {
			return fmt.Errorf("storing the uploads: %w", err)
		}
	}
	if len(spec.CopyAttachments) == 0 {
		return nil
	}
	_, err := e.Uploads.CopyAttachments(ctx, id, spec.CopyAttachments)
	if errors.Is(err, store.ErrNoAttachment) {
		return outcome.Permanent(err)
	}
	if err != nil {
		return fmt.Errorf("copying the attachments: %w", err)
	}
	return nil
}
