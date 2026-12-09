package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// Uploads are the files the owner attached to a new task in the web app
// (*store.Store): read to attach them to the created task, then copied
// into its attachments.
type Uploads interface {
	UploadContent(ctx context.Context, id int64) (store.Upload, []byte, error)
	AttachUpload(ctx context.Context, a store.UploadAttachment) error
	StoredAttachmentIDs(ctx context.Context, vikunjaIDs []int64) (map[int64]int64, error)
}

// errNoUploads is a create-task with attachments and no upload store.
var errNoUploads = errors.New("no upload store")

// uploadPrefix starts the file name an upload is attached under: its id,
// which finds it again among the task's attachments (two screenshots
// pasted are both image.png).
func uploadPrefix(id int64) string {
	return strconv.FormatInt(id, 10) + "-"
}

// uploadAttachment is the attachment of t made of upload id, false when
// it has none.
func uploadAttachment(t Task, id int64) (TaskAttachment, bool) {
	for _, a := range t.Attachments {
		if strings.HasPrefix(a.File.Name, uploadPrefix(id)) {
			return a, true
		}
	}
	return TaskAttachment{}, false
}

// uploadsAttached reports every upload of spec attached to t.
func uploadsAttached(t Task, spec route.NewTaskSpec) bool {
	for _, id := range spec.Attachments {
		if _, ok := uploadAttachment(t, id); !ok {
			return false
		}
	}
	return true
}

// attachUploads attaches to t each upload of spec it lacks, in order,
// and returns t with them.
func (e *Executor) attachUploads(ctx context.Context, t Task, spec route.NewTaskSpec) (Task, error) {
	for _, id := range spec.Attachments {
		if _, ok := uploadAttachment(t, id); ok {
			continue
		}
		if e.Uploads == nil {
			return t, worker.Permanent(errNoUploads)
		}
		u, content, err := e.Uploads.UploadContent(ctx, id)
		if errors.Is(err, store.ErrNoUpload) {
			return t, worker.Permanent(err)
		}
		if err != nil {
			return t, fmt.Errorf("reading upload %d: %w", id, err)
		}
		a, err := e.W.AddAttachment(ctx, t.ID, uploadPrefix(id)+u.FileName, u.ContentType, content)
		if err != nil {
			return t, err
		}
		t.Attachments = append(t.Attachments, a)
	}
	return t, nil
}

// recordUnattached returns attachErr, the failure to attach an upload
// to t; a permanent one (Vikunja refuses the file, the upload is gone)
// first stamps t's row and records it in its parent's thread, so the
// task created stays known to Gordon. Its first message is not queued:
// its run would miss the attachment.
func (e *Executor) recordUnattached(ctx context.Context, a action.Action, t Task, spec route.NewTaskSpec, attachErr error) error {
	if !worker.IsPermanent(attachErr) {
		return attachErr
	}
	if err := e.stampNewTask(ctx, t.ID, spec); err != nil {
		return err
	}
	if err := e.recordBranch(ctx, a, t.ID, spec); err != nil {
		return err
	}
	return attachErr
}

// uploadsStored reports every upload of spec attached to t stored among
// Gordon's attachments; one not attached (a task done before it was) is
// not looked for.
func (e *Executor) uploadsStored(ctx context.Context, t Task, spec route.NewTaskSpec) (bool, error) {
	var ids []int64
	for _, id := range spec.Attachments {
		if a, ok := uploadAttachment(t, id); ok {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return true, nil
	}
	if e.Uploads == nil {
		return false, worker.Permanent(errNoUploads)
	}
	stored, err := e.Uploads.StoredAttachmentIDs(ctx, ids)
	return err == nil && len(stored) == len(ids), err
}

// storeUploads copies each upload of spec attached to t into Gordon's
// attachments of t, under the attachment Vikunja made of it; its row
// must be written.
func (e *Executor) storeUploads(ctx context.Context, t Task, spec route.NewTaskSpec) error {
	for _, id := range spec.Attachments {
		a, ok := uploadAttachment(t, id)
		if !ok {
			continue
		}
		if e.Uploads == nil {
			return worker.Permanent(errNoUploads)
		}
		err := e.Uploads.AttachUpload(ctx, store.UploadAttachment{Upload: id, Task: t.ID, Attachment: a.ID,
			FileName: a.File.Name, CreatedAt: a.Created, Author: a.CreatedBy.Username})
		if errors.Is(err, store.ErrNoUpload) {
			return worker.Permanent(err)
		}
		if err != nil {
			return fmt.Errorf("storing upload %d: %w", id, err)
		}
	}
	return nil
}
