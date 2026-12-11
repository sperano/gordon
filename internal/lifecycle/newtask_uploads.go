package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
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

// newTaskGordonID is the Gordon id of the row of Vikunja task id; ok is
// false while it has none (the stamp or the task sync writes it).
func (e *Executor) newTaskGordonID(ctx context.Context, id int64) (gordon int64, ok bool, err error) {
	if e.Tasks == nil {
		return 0, false, worker.Permanent(errNoNewTaskRows)
	}
	gordon, _, err = e.Tasks.TaskByVikunjaID(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, false, nil
	case err != nil:
		return 0, false, fmt.Errorf("reading the task row: %w", err)
	}
	return gordon, true, nil
}

// uploadsStored reports every upload of spec copied into the attachments
// of Vikunja task id's row.
func (e *Executor) uploadsStored(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	if len(spec.Attachments) == 0 {
		return true, nil
	}
	if e.Uploads == nil {
		return false, worker.Permanent(errNoUploads)
	}
	gordon, ok, err := e.newTaskGordonID(ctx, id)
	if err != nil || !ok {
		return false, err
	}
	return e.Uploads.UploadsCopied(ctx, gordon, spec.Attachments)
}

// storeUploads copies each upload of spec into the attachments of
// Vikunja task id's row, which must be written: until it is, a retry
// copies them. An upload gone or another task's is Permanent.
func (e *Executor) storeUploads(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	if len(spec.Attachments) == 0 {
		return nil
	}
	if e.Uploads == nil {
		return worker.Permanent(errNoUploads)
	}
	gordon, ok, err := e.newTaskGordonID(ctx, id)
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("task %d has no row yet: %w", id, store.ErrUploadTask)
	}
	_, err = e.Uploads.CopyUploads(ctx, gordon, spec.Attachments)
	if errors.Is(err, store.ErrNoUpload) || errors.Is(err, store.ErrUploadElsewhere) {
		return worker.Permanent(err)
	}
	if err != nil {
		return fmt.Errorf("storing the uploads: %w", err)
	}
	return nil
}
