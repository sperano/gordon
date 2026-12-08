package vikunjaimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/upstream"
)

// fakeBase is when the fake's tasks were created.
var fakeBase = time.Date(2025, 2, 1, 8, 0, 0, 0, time.UTC)

// fakeVikunja is Vikunja in memory: projects, tasks, comments and
// attachments, with transient failures to inject.
type fakeVikunja struct {
	mu       sync.Mutex
	projects []upstream.Project
	tasks    map[int64]upstream.ImportTask
	comments map[int64][]event.TaskComment
	atts     map[int64][]upstream.Attachment
	content  map[int64][]byte
	// transient fails the next n reads of a key (comments/<task>,
	// task/<task>, attachment/<id>, list) as unavailable.
	transient map[string]int
	// gone answers 404 for an attachment's content.
	gone map[int64]bool
	// onRead runs before each single-task read (the import's fresh read).
	onRead func(id int64)
	// fields are task fields Gordon does not model, in the task object.
	fields map[int64]map[string]any
	// missing makes the next n listings of a task's attachments miss its
	// last one, as unordered pages can; noCount drops Vikunja's count
	// header.
	missing map[int64]int
	noCount bool
	// rotating makes each listing of a task's attachments miss another
	// one, in turn.
	rotating map[int64]int
	// descriptions are project descriptions, in the project objects.
	descriptions map[int64]string
	// single are fields only a single task's read has (Vikunja's
	// subscription of the reader), none of the listings.
	single map[string]any
	// unlisted are tasks a project's own listing leaves out (a listing
	// that lost them, for the cross-check to find).
	unlisted map[int64]bool
	// projectReads counts the listings of the projects.
	projectReads int
}

func newFake() *fakeVikunja {
	return &fakeVikunja{tasks: map[int64]upstream.ImportTask{}, comments: map[int64][]event.TaskComment{},
		atts: map[int64][]upstream.Attachment{}, content: map[int64][]byte{}, transient: map[string]int{},
		gone: map[int64]bool{}, unlisted: map[int64]bool{},
		fields: map[int64]map[string]any{}, descriptions: map[int64]string{}, missing: map[int64]int{},
		rotating: map[int64]int{}}
}

// task adds a task of project p.
func (f *fakeVikunja) task(id, p int64, done bool, labels ...string) *fakeVikunja {
	t := event.Task{ID: id, ProjectID: p, Title: fmt.Sprintf("task %d", id), Done: done, Labels: labels,
		Description: fmt.Sprintf("<p>description %d</p>", id)}
	f.put(upstream.ImportTask{Task: t, Created: fakeBase.Add(time.Duration(id) * time.Minute)})
	return f
}

func (f *fakeVikunja) put(it upstream.ImportTask) {
	obj := map[string]any{"id": it.Task.ID, "title": it.Task.Title, "related_tasks": it.Relations}
	maps.Copy(obj, f.fields[it.Task.ID])
	raw, err := json.Marshal(obj)
	if err != nil {
		panic(err)
	}
	it.Raw = raw
	f.tasks[it.Task.ID] = it
}

// edit changes task id under the lock.
func (f *fakeVikunja) edit(id int64, fn func(*upstream.ImportTask)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.tasks[id]
	fn(&it)
	f.put(it)
}

func (f *fakeVikunja) comment(task, id int64, author, body string) *fakeVikunja {
	f.comments[task] = append(f.comments[task], event.TaskComment{ID: id, Author: author, Body: body,
		Created: fakeBase.Add(time.Duration(task)*time.Minute + time.Duration(id)*time.Second)})
	return f
}

func (f *fakeVikunja) attach(task, id int64, mime string, data []byte) *fakeVikunja {
	f.atts[task] = append(f.atts[task], upstream.Attachment{ID: id, Name: fmt.Sprintf("file-%d", id), Mime: mime,
		Size: int64(len(data)), Created: fakeBase, Author: "eric"})
	f.content[id] = data
	return f
}

// relate adds a relation of kind from task to other (one side only, as
// Vikunja lists it on task).
func (f *fakeVikunja) relate(task int64, kind string, other int64) *fakeVikunja {
	it := f.tasks[task]
	if it.Relations == nil {
		it.Relations = map[string][]int64{}
	}
	it.Relations[kind] = append(it.Relations[kind], other)
	r := event.Related{ID: other}
	switch kind {
	case "subtask":
		it.Task.Relations.Subtasks = append(it.Task.Relations.Subtasks, r)
	case "parenttask":
		it.Task.Relations.Parents = append(it.Task.Relations.Parents, r)
	case "blocked":
		it.Task.Relations.BlockedBy = append(it.Task.Relations.BlockedBy, r)
	case "blocking":
		it.Task.Relations.Blocking = append(it.Task.Relations.Blocking, r)
	case "related":
		it.Task.Relations.Related = append(it.Task.Relations.Related, r)
	}
	f.put(it)
	return f
}

var errUnavailable = &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.Unavailable, Status: 503,
	Err: errors.New("unavailable")}

func (f *fakeVikunja) fail(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.transient[key] > 0 {
		f.transient[key]--
		return errUnavailable
	}
	return nil
}

// Projects lists the fake's projects, each with its object.
func (f *fakeVikunja) Projects(context.Context) ([]upstream.Project, error) {
	f.projectReads++
	out := slices.Clone(f.projects)
	for i, p := range out {
		if p.Raw == nil {
			raw, err := json.Marshal(map[string]any{"id": p.ID, "title": p.Title, "is_archived": p.Archived,
				"description": f.descriptions[p.ID]})
			if err != nil {
				return nil, err
			}
			out[i].Raw = raw
		}
	}
	return out, f.fail("projects")
}

// ProjectViews is a project's views: one Kanban view and its buckets.
func (f *fakeVikunja) ProjectViews(_ context.Context, project int64) (json.RawMessage, error) {
	if err := f.fail("views"); err != nil {
		return nil, err
	}
	return json.RawMessage(fmt.Sprintf(`{"views":[{"id":%d,"view_kind":"kanban"}],"buckets":{"%d":[{"title":"Doing"}]}}`,
		project, project)), nil
}

// ImportTasks is the global listing as Vikunja v2.7.1 answers it: the
// tasks of the projects not archived only (getRelevantProjectsFromCollection).
func (f *fakeVikunja) ImportTasks(_ context.Context, filter string) ([]upstream.ImportTask, error) {
	if err := f.fail("list"); err != nil {
		return nil, err
	}
	var done bool
	var project int64
	if _, err := fmt.Sscanf(filter, "done = %t && project = %d", &done, &project); err != nil {
		return nil, fmt.Errorf("filter %q: %w", filter, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.archived(project) {
		return nil, nil
	}
	var out []upstream.ImportTask
	for _, id := range slices.Sorted(maps.Keys(f.tasks)) {
		if t := f.tasks[id]; t.Task.ProjectID == project && t.Task.Done == done {
			out = append(out, t)
		}
	}
	return out, nil
}

// ProjectTasks is a project's own listing: every task, open and done,
// archived project or not, but those unlisted.
func (f *fakeVikunja) ProjectTasks(_ context.Context, project int64) ([]upstream.ImportTask, error) {
	if err := f.fail("list"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []upstream.ImportTask
	for _, id := range slices.Sorted(maps.Keys(f.tasks)) {
		if t := f.tasks[id]; t.Task.ProjectID == project && !f.unlisted[id] {
			out = append(out, t)
		}
	}
	return out, nil
}

// archived reports a project the fake lists archived.
func (f *fakeVikunja) archived(project int64) bool {
	return slices.ContainsFunc(f.projects, func(p upstream.Project) bool { return p.ID == project && p.Archived })
}

func (f *fakeVikunja) ImportTask(_ context.Context, id int64) (upstream.ImportTask, error) {
	if f.onRead != nil {
		f.onRead(id)
	}
	if err := f.fail(fmt.Sprintf("task/%d", id)); err != nil {
		return upstream.ImportTask{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[id]
	if !ok {
		return t, &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.NotFound, Status: 404,
			Err: errors.New("not found")}
	}
	if len(f.single) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(t.Raw, &obj); err != nil {
			return t, err
		}
		maps.Copy(obj, f.single)
		raw, err := json.Marshal(obj)
		t.Raw = raw
		return t, err
	}
	return t, nil
}

func (f *fakeVikunja) ImportComments(_ context.Context, id int64) ([]event.TaskComment, error) {
	if err := f.fail(fmt.Sprintf("comments/%d", id)); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.comments[id]), nil
}

func (f *fakeVikunja) Attachments(_ context.Context, task int64) ([]upstream.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.atts[task])
	if n, ok := f.rotating[task]; ok && len(out) > 0 {
		f.rotating[task]++
		return slices.Delete(out, n%len(out), n%len(out)+1), nil
	}
	if f.missing[task] > 0 && len(out) > 0 {
		f.missing[task]--
		out = out[:len(out)-1]
	}
	return out, nil
}

// AttachmentCount is Vikunja's count of a task's attachments, unless
// noCount.
func (f *fakeVikunja) AttachmentCount(_ context.Context, task int64) (int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noCount {
		return 0, false, nil
	}
	return len(f.atts[task]), true, nil
}

func (f *fakeVikunja) StreamAttachment(_ context.Context, _, id int64, read func(io.Reader, string) error) error {
	if err := f.fail(fmt.Sprintf("attachment/%d", id)); err != nil {
		return err
	}
	if f.gone[id] {
		return &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.NotFound, Status: 404,
			Err: errors.New("not found")}
	}
	return read(bytes.NewReader(f.content[id]), "application/octet-stream")
}
