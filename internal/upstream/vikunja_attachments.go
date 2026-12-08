package upstream

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// MaxAttachments bounds one task's attachment listing, far past any real
// task's: more is Invalid (a listing that never ends).
const MaxAttachments = 10000

// paginationTotalPages is the header in which Vikunja (v2.7.1,
// web/handler/read_all.go) answers a listing's page count: the total
// item count over the page size, rounded up, 0 for no item.
const paginationTotalPages = "x-pagination-total-pages"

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

// Attachments lists a task's attachments (GET /tasks/{id}/attachments),
// page after page until an empty page or one with no attachment not seen
// already, each once: never a short page, as the server's page size may
// be below TaskPageSize. Vikunja orders the pages by nothing, so a
// listing can still miss one (AttachmentCount checks). An attachment
// Vikunja files under another task is Invalid.
func (v Vikunja) Attachments(ctx context.Context, task int64) ([]Attachment, error) {
	if task <= 0 {
		return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("task id %d", task)}
	}
	var out []Attachment
	seen := map[int64]bool{}
	for page := 1; ; page++ {
		items, err := v.attachmentPage(ctx, task, url.Values{"page": {strconv.Itoa(page)}})
		if err != nil {
			return nil, err
		}
		fresh := 0
		for _, a := range items {
			if !seen[a.ID] {
				seen[a.ID], fresh = true, fresh+1
				out = append(out, a.toAttachment())
			}
		}
		if fresh == 0 {
			return out, nil
		}
		if len(out) > MaxAttachments {
			return nil, &Error{Provider: ProviderVikunja, Class: Invalid,
				Err: fmt.Errorf("attachments of task %d: more than %d", task, MaxAttachments)}
		}
	}
}

// AttachmentCount is how many attachments Vikunja counts for a task: the
// page count of a listing one a page (paginationTotalPages), a count
// independent of the pages' order; false when the header is absent.
func (v Vikunja) AttachmentCount(ctx context.Context, task int64) (int, bool, error) {
	if task <= 0 {
		return 0, false, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("task id %d", task)}
	}
	var items []vikunjaAttachment
	header, err := v.Client.getHeader(ctx, fmt.Sprintf("/tasks/%d/attachments", task),
		url.Values{"page": {"1"}, "per_page": {"1"}}, &items, paginationTotalPages)
	if err != nil || header == "" {
		return 0, false, err
	}
	n, err := strconv.Atoi(header)
	if err != nil || n < 0 {
		return 0, false, &Error{Provider: ProviderVikunja, Class: Invalid,
			Err: fmt.Errorf("%s %q", paginationTotalPages, header)}
	}
	return n, true, nil
}

// attachmentPage reads one page of a task's attachments.
func (v Vikunja) attachmentPage(ctx context.Context, task int64, q url.Values) ([]vikunjaAttachment, error) {
	var items []vikunjaAttachment
	err := v.Client.get(ctx, fmt.Sprintf("/tasks/%d/attachments", task), q, &items, func() error {
		for _, a := range items {
			if a.TaskID != task {
				return fmt.Errorf("attachment %d of task %d listed under task %d", a.ID, a.TaskID, task)
			}
		}
		return nil
	})
	return items, err
}

func (a vikunjaAttachment) toAttachment() Attachment {
	at := Attachment{ID: a.ID, Name: a.File.Name, Mime: a.File.Mime, Size: a.File.Size, Created: a.Created}
	if a.CreatedBy != nil {
		at.Author = a.CreatedBy.Username
	}
	return at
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
