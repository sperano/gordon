package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/worker"
)

// TaskAttachment is a file attached to a task, as Vikunja embeds it in
// the task and answers its upload.
type TaskAttachment struct {
	ID        int64          `json:"id"`
	File      AttachmentFile `json:"file"`
	Created   time.Time      `json:"created"`
	CreatedBy User           `json:"created_by"`
}

// AttachmentFile is an attachment's file.
type AttachmentFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// attachmentField is the multipart field Vikunja reads an upload's files
// from.
const attachmentField = "files"

// attachmentAnswer is Vikunja's answer to an upload: the attachments it
// made, and why it made none of a file.
type attachmentAnswer struct {
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Success []TaskAttachment `json:"success"`
}

// AddAttachment attaches content to a task as the file name, of
// contentType (PUT /tasks/{id}/attachments, multipart), and returns the
// attachment Vikunja made. An answer making none is Permanent, with
// Vikunja's reason.
func (w *Writer) AddAttachment(ctx context.Context, task int64, name, contentType string, content []byte) (TaskAttachment, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, attachmentField, name))
	h.Set("Content-Type", contentType)
	part, err := mw.CreatePart(h)
	if err == nil {
		_, err = part.Write(content)
	}
	if err == nil {
		err = mw.Close()
	}
	if err != nil {
		return TaskAttachment{}, worker.Permanent(err)
	}
	var answer attachmentAnswer
	path := fmt.Sprintf("/tasks/%d/attachments", task)
	if err := w.send(ctx, http.MethodPut, path, nil, &body, mw.FormDataContentType(), &answer); err != nil {
		return TaskAttachment{}, err
	}
	if len(answer.Success) != 1 {
		var reasons []string
		for _, e := range answer.Errors {
			reasons = append(reasons, e.Message)
		}
		return TaskAttachment{}, worker.Permanent(fmt.Errorf("vikunja attached %d files of %s to task %d: %w",
			len(answer.Success), name, task, errors.New(strings.Join(reasons, "; "))))
	}
	return answer.Success[0], nil
}
