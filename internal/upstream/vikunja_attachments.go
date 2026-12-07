package upstream

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// maxAttachmentPages bounds one attachment listing: 500 attachments at
// Vikunja's 50 a page.
const maxAttachmentPages = 10

// Attachment is a file attached to a Vikunja task.
type Attachment struct {
	ID      int64
	Name    string
	Mime    string
	Size    int64
	Created time.Time
	// Author is the username of who attached it, "" when Vikunja names
	// no one.
	Author string
}

type vikunjaAttachment struct {
	ID     int64 `json:"id"`
	TaskID int64 `json:"task_id"`
	File   struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
		Size int64  `json:"size"`
	} `json:"file"`
	Created   time.Time    `json:"created"`
	CreatedBy *vikunjaUser `json:"created_by"`
}

// Attachments lists a task's attachments in Vikunja's order (GET
// /tasks/{id}/attachments, page after page until a short one). An
// attachment Vikunja files under another task is Invalid.
func (v Vikunja) Attachments(ctx context.Context, task int64) ([]Attachment, error) {
	if task <= 0 {
		return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("task id %d", task)}
	}
	var out []Attachment
	for page := 1; page <= maxAttachmentPages; page++ {
		var items []vikunjaAttachment
		query := url.Values{"page": {strconv.Itoa(page)}}
		err := v.Client.get(ctx, fmt.Sprintf("/tasks/%d/attachments", task), query, &items, func() error {
			for _, a := range items {
				if a.TaskID != task {
					return fmt.Errorf("attachment %d of task %d listed under task %d", a.ID, a.TaskID, task)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for _, a := range items {
			at := Attachment{ID: a.ID, Name: a.File.Name, Mime: a.File.Mime, Size: a.File.Size, Created: a.Created}
			if a.CreatedBy != nil {
				at.Author = a.CreatedBy.Username
			}
			out = append(out, at)
		}
		if len(items) < TaskPageSize {
			return out, nil
		}
	}
	return nil, &Error{Provider: ProviderVikunja, Class: Invalid,
		Err: fmt.Errorf("attachments of task %d: more than %d pages", task, maxAttachmentPages)}
}

// AttachmentContent reads one attachment's bytes (GET
// /tasks/{task}/attachments/{id}), capped at maxBytes (at most
// MaxResponseBytes: a larger file is Invalid), with the Content-Type
// Vikunja served it as.
func (v Vikunja) AttachmentContent(ctx context.Context, task, id int64, maxBytes int) ([]byte, string, error) {
	if task <= 0 || id <= 0 || maxBytes <= 0 {
		return nil, "", &Error{Provider: ProviderVikunja, Class: Invalid,
			Err: fmt.Errorf("task id %d, attachment id %d, budget %d", task, id, maxBytes)}
	}
	return v.Client.getRaw(ctx, fmt.Sprintf("/tasks/%d/attachments/%d", task, id), maxBytes)
}
