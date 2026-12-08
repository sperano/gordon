package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/event"
)

// The reads of the Vikunja import (gordon import-vikunja): whole
// projects, open and closed tasks alike, with what the task sync leaves
// out (times, every relation kind, the task as Vikunja answered it),
// every comment and the attachments' bytes, streamed. Still GET only.

// maxImportTaskPages bounds one import listing: 20 000 tasks of a project.
const maxImportTaskPages = 400

// maxProjectPages bounds the project listing: 2500 projects.
const maxProjectPages = 50

// ImportCommentsMaxBytes caps the comments of one task the import reads.
const ImportCommentsMaxBytes = MaxResponseBytes

// ImportTask is a task as the import reads it.
type ImportTask struct {
	Task    event.Task
	Created time.Time
	Updated time.Time
	// DoneAt is when it was done; zero for an open task.
	DoneAt time.Time
	// Relations are its related tasks' ids by Vikunja's relation kind,
	// every kind (Task.Relations has only those Gordon models).
	Relations map[string][]int64
	// Raw is the task object as Vikunja answered it.
	Raw json.RawMessage
}

// importFields are what an import task adds to vikunjaTask.
type importFields struct {
	Created time.Time                  `json:"created"`
	Updated time.Time                  `json:"updated"`
	DoneAt  time.Time                  `json:"done_at"`
	Related map[string][]event.Related `json:"related_tasks"`
}

// importTask decodes one task object of a listing or a read.
func importTask(raw json.RawMessage) (ImportTask, error) {
	var t vikunjaTask
	var f importFields
	if err := json.Unmarshal(raw, &t); err != nil {
		return ImportTask{}, err
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return ImportTask{}, err
	}
	out := ImportTask{Task: t.toTask(), Created: f.Created, Updated: f.Updated, Raw: raw}
	if t.Done {
		out.DoneAt = f.DoneAt
	}
	for kind, tasks := range f.Related {
		for _, r := range tasks {
			if out.Relations == nil {
				out.Relations = map[string][]int64{}
			}
			out.Relations[kind] = append(out.Relations[kind], r.ID)
		}
	}
	return out, nil
}

// ImportTasks lists every task matching a Vikunja filter through the
// global listing (GET /tasks), page by page until an empty or all-seen
// page, with their buckets. Vikunja (v2.7.1, getRelevantProjectsFromCollection)
// lists there only the tasks of projects that are not archived: the
// import reads a project's tasks with ProjectTasks, and this listing
// only to cross-check it.
func (v Vikunja) ImportTasks(ctx context.Context, filter string) ([]ImportTask, error) {
	return v.importTaskPages(ctx, "/tasks", url.Values{"filter": {filter}})
}

// ProjectTasks lists every task of a project, open and done, archived
// project or not (GET /projects/{id}/tasks without a view: no view's
// saved filter, no Kanban bucket, no done filter), by id, page by page
// until an empty or all-seen page, with their buckets.
func (v Vikunja) ProjectTasks(ctx context.Context, project int64) ([]ImportTask, error) {
	if project <= 0 {
		return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("project id %d", project)}
	}
	return v.importTaskPages(ctx, fmt.Sprintf("/projects/%d/tasks", project),
		url.Values{"sort_by": {"id"}, "order_by": {"asc"}})
}

// importTaskPages reads a task listing at path, base its query, page by
// page until an empty or all-seen page.
func (v Vikunja) importTaskPages(ctx context.Context, path string, base url.Values) ([]ImportTask, error) {
	var out []ImportTask
	seen := map[int64]bool{}
	for page := 1; page <= maxImportTaskPages+1; page++ {
		q := url.Values{"expand": {"buckets"}, "per_page": {strconv.Itoa(TaskPageSize)}, "page": {strconv.Itoa(page)}}
		maps.Copy(q, base)
		var items []json.RawMessage
		if err := v.Client.get(ctx, path, q, &items, nil); err != nil {
			return nil, err
		}
		fresh := 0
		for _, raw := range items {
			t, err := importTask(raw)
			if err != nil {
				return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Path: path, Err: err}
			}
			if !seen[t.Task.ID] {
				seen[t.Task.ID], fresh = true, fresh+1
				out = append(out, t)
			}
		}
		if fresh == 0 {
			return out, nil
		}
	}
	return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Path: path,
		Err: fmt.Errorf("more than %d task pages", maxImportTaskPages)}
}

// ImportTask reads one task as the import does (GET /tasks/{id}).
func (v Vikunja) ImportTask(ctx context.Context, id int64) (ImportTask, error) {
	if id <= 0 {
		return ImportTask{}, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("task id %d", id)}
	}
	var raw json.RawMessage
	var out ImportTask
	path := fmt.Sprintf("/tasks/%d", id)
	err := v.Client.get(ctx, path, url.Values{"expand": {"buckets"}}, &raw, func() error {
		var err error
		if out, err = importTask(raw); err != nil {
			return err
		}
		if out.Task.ID != id {
			return fmt.Errorf("asked for task %d, got %d", id, out.Task.ID)
		}
		return nil
	})
	return out, err
}

// ImportComments reads every comment of a task, oldest first, up to
// ImportCommentsMaxBytes.
func (v Vikunja) ImportComments(ctx context.Context, id int64) ([]event.TaskComment, error) {
	raw, err := v.Comments(ctx, id, ImportCommentsMaxBytes)
	if err != nil {
		return nil, err
	}
	var items []vikunjaComment
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: err}
	}
	out := make([]event.TaskComment, len(items))
	for i, c := range items {
		out[i] = c.toComment()
	}
	return out, nil
}

// Project is a Vikunja project.
type Project struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Archived bool   `json:"is_archived"`
}

// Projects lists every project the token's user sees, archived ones
// included (GET /projects?is_archived=true, page by page until an empty
// or all-seen page).
func (v Vikunja) Projects(ctx context.Context) ([]Project, error) {
	var out []Project
	seen := map[int64]bool{}
	for page := 1; page <= maxProjectPages+1; page++ {
		q := url.Values{"is_archived": {"true"}, "per_page": {strconv.Itoa(TaskPageSize)}, "page": {strconv.Itoa(page)}}
		var items []Project
		if err := v.Client.get(ctx, "/projects", q, &items, nil); err != nil {
			return nil, err
		}
		fresh := 0
		for _, p := range items {
			if !seen[p.ID] {
				seen[p.ID], fresh = true, fresh+1
				out = append(out, p)
			}
		}
		if fresh == 0 {
			return out, nil
		}
	}
	return nil, &Error{Provider: ProviderVikunja, Class: Invalid,
		Err: fmt.Errorf("more than %d project pages", maxProjectPages)}
}

// AttachmentPath is the API path of a task's attachment.
func AttachmentPath(task, id int64) string { return fmt.Sprintf("/tasks/%d/attachments/%d", task, id) }

// StreamAttachment reads one attachment's bytes (GET
// /tasks/{task}/attachments/{id}) through read, unbuffered, with the
// Content-Type Vikunja served it as: read bounds what it reads. An error
// of read that is not a failure to read the body comes back as it is.
func (v Vikunja) StreamAttachment(ctx context.Context, task, id int64,
	read func(body io.Reader, contentType string) error) error {
	if task <= 0 || id <= 0 {
		return &Error{Provider: ProviderVikunja, Class: Invalid,
			Err: fmt.Errorf("task id %d, attachment id %d", task, id)}
	}
	return v.Client.stream(ctx, AttachmentPath(task, id), read)
}
