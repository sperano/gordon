package upstream

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const importTaskJSON = `{"id":5,"project_id":136,"title":"T","description":"<p>d</p>","done":true,
	"created":"2026-01-02T03:04:05Z","updated":"2026-02-02T03:04:05Z","done_at":"2026-03-02T03:04:05Z",
	"related_tasks":{"subtask":[{"id":6}],"precedes":[{"id":7},{"id":8}]},"labels":[{"title":"local"}]}`

func TestVikunjaImportTasks(t *testing.T) {
	var queries []string
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query().Get("filter")+"/"+r.URL.Query().Get("page"))
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, "["+importTaskJSON+"]")
			return
		}
		fmt.Fprint(w, "["+importTaskJSON+"]") // all seen: the end
	})
	got, err := Vikunja{c}.ImportTasks(ctx, "project = 136")
	if err != nil || len(got) != 1 {
		t.Fatalf("ImportTasks = %+v, %v", got, err)
	}
	it := got[0]
	if it.Task.ID != 5 || !it.Task.Done || it.Task.Description != "<p>d</p>" || !it.Task.HasLabel("local") {
		t.Errorf("task %+v", it.Task)
	}
	if want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC); !it.Created.Equal(want) {
		t.Errorf("created %v, want %v", it.Created, want)
	}
	if want := time.Date(2026, 3, 2, 3, 4, 5, 0, time.UTC); !it.DoneAt.Equal(want) {
		t.Errorf("done at %v, want %v", it.DoneAt, want)
	}
	if want := map[string][]int64{"subtask": {6}, "precedes": {7, 8}}; !reflect.DeepEqual(it.Relations, want) {
		t.Errorf("relations %v, want %v", it.Relations, want)
	}
	if len(it.Task.Relations.Subtasks) != 1 || !strings.Contains(string(it.Raw), `"precedes"`) {
		t.Errorf("typed relations %+v, raw %s", it.Task.Relations, it.Raw)
	}
	if !reflect.DeepEqual(queries, []string{"project = 136/1", "project = 136/2"}) ||
		!reflect.DeepEqual(o.results, []string{"vikunja/ok", "vikunja/ok"}) {
		t.Errorf("queries %v, observed %v", queries, o.results)
	}
}

// TestVikunjaProjectTasks: a project's tasks are read through its own
// listing (which admits an archived project), without a view, a filter
// or a bucket, by id, every page until an empty one.
func TestVikunjaProjectTasks(t *testing.T) {
	var reads []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		reads = append(reads, r.URL.Path+"/"+q.Get("page"))
		if q.Has("filter") || q.Get("sort_by") != "id" || q.Get("order_by") != "asc" || q.Get("expand") != "buckets" ||
			q.Get("per_page") != "50" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		switch q.Get("page") {
		case "1":
			fmt.Fprint(w, "["+importTaskJSON+"]")
		case "2":
			fmt.Fprint(w, "["+strings.Replace(importTaskJSON, `"id":5`, `"id":6`, 1)+"]")
		default:
			fmt.Fprint(w, "[]")
		}
	})
	got, err := Vikunja{c}.ProjectTasks(ctx, 136)
	if err != nil || len(got) != 2 || got[0].Task.ID != 5 || got[1].Task.ID != 6 {
		t.Fatalf("ProjectTasks = %+v, %v", got, err)
	}
	want := []string{"/projects/136/tasks/1", "/projects/136/tasks/2", "/projects/136/tasks/3"}
	if !reflect.DeepEqual(reads, want) {
		t.Errorf("reads %v, want %v", reads, want)
	}
	if _, err := (Vikunja{c}).ProjectTasks(ctx, -1); ClassOf(err) != Invalid {
		t.Fatalf("a pseudo-project: %v", err)
	}
}

func TestVikunjaImportTaskOpenHasNoDoneTime(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/tasks/") || r.URL.Query().Get("expand") != "buckets" {
			t.Errorf("read %s", r.URL)
		}
		fmt.Fprint(w, strings.Replace(importTaskJSON, `"done":true`, `"done":false`, 1))
	})
	it, err := Vikunja{c}.ImportTask(ctx, 5)
	if err != nil || it.Task.Done || !it.DoneAt.IsZero() {
		t.Fatalf("ImportTask = %+v, %v", it, err)
	}
	if _, err := (Vikunja{c}).ImportTask(ctx, 6); ClassOf(err) != Invalid {
		t.Fatalf("another task's answer: %v", err)
	}
	if _, err := (Vikunja{c}).ImportTask(ctx, 0); ClassOf(err) != Invalid {
		t.Fatalf("id 0: %v", err)
	}
}

func TestVikunjaProjects(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects" || r.URL.Query().Get("is_archived") != "true" {
			t.Errorf("read %s", r.URL)
		}
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `[{"id":1,"title":"Inbox"},{"id":9,"title":"Old","is_archived":true}]`)
			return
		}
		fmt.Fprint(w, `[]`)
	})
	got, err := Vikunja{c}.Projects(ctx)
	if len(got) == 2 && string(got[1].Raw) != `{"id":9,"title":"Old","is_archived":true}` {
		t.Errorf("raw %s", got[1].Raw)
	}
	for i := range got {
		got[i].Raw = nil
	}
	want := []Project{{ID: 1, Title: "Inbox"}, {ID: 9, Title: "Old", Archived: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Projects = %+v, %v; want %+v", got, err, want)
	}
}

// TestVikunjaProjectViews: a project's views and its Kanban views'
// buckets, as Vikunja answered them.
func TestVikunjaProjectViews(t *testing.T) {
	var reads []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		reads = append(reads, r.URL.Path)
		switch r.URL.Path {
		case "/projects/3/views":
			fmt.Fprint(w, `[{"id":1,"view_kind":"list"},{"id":2,"view_kind":"kanban"}]`)
		case "/projects/3/views/2/buckets":
			fmt.Fprint(w, `[{"id":7,"title":"Doing"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	got, err := Vikunja{c}.ProjectViews(ctx, 3)
	want := `{"buckets":{"2":[{"id":7,"title":"Doing"}]},"views":[{"id":1,"view_kind":"list"},{"id":2,"view_kind":"kanban"}]}`
	if err != nil || string(got) != want {
		t.Fatalf("ProjectViews = %s, %v", got, err)
	}
	if !reflect.DeepEqual(reads, []string{"/projects/3/views", "/projects/3/views/2/buckets"}) {
		t.Errorf("reads %v", reads)
	}
	if _, err := (Vikunja{c}).ProjectViews(ctx, -1); ClassOf(err) != Invalid {
		t.Fatalf("a pseudo-project: %v", err)
	}
}

func TestVikunjaImportComments(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `[{"id":9,"comment":"<p>hi</p>","author":{"username":"eric"},"created":"2026-01-02T03:04:05Z",`+
				`"updated":"2026-01-03T03:04:05Z"}]`)
			return
		}
		fmt.Fprint(w, `[]`)
	})
	got, err := Vikunja{c}.ImportComments(ctx, 5)
	if err != nil || len(got) != 1 || got[0].ID != 9 || got[0].Author != "eric" || got[0].Body != "<p>hi</p>" ||
		!got[0].Updated.Equal(time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("ImportComments = %+v, %v", got, err)
	}
}

// commentJSON is comment id as Vikunja lists it, its body body.
func commentJSON(id int, body string) string {
	return fmt.Sprintf(`{"id":%d,"comment":%q,"author":{"username":"eric"},"created":"2026-01-02T03:04:05Z"}`, id, body)
}

// TestVikunjaImportCommentsPastTheCaps: no page cap, and a page over the
// response cap is read again a comment a page from its first comment on.
func TestVikunjaImportCommentsPastTheCaps(t *testing.T) {
	const pages = 30 // past the live path's 20-page cap
	var reads []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, perPage := q.Get("page"), q.Get("per_page")
		reads = append(reads, page+"/"+perPage)
		n := 0
		fmt.Sscan(page, &n)
		switch {
		case perPage == "" && n <= pages:
			fmt.Fprint(w, "["+commentJSON(n, "c")+"]")
		case perPage == "" && n == pages+1: // two comments over the response cap
			big := strings.Repeat("x", MaxResponseBytes/2+1)
			fmt.Fprint(w, "["+commentJSON(n, big)+","+commentJSON(n+1, big)+"]")
		case perPage == "1" && n <= pages+2:
			fmt.Fprint(w, "["+commentJSON(n, "big")+"]")
		default:
			fmt.Fprint(w, "[]")
		}
	})
	got, err := Vikunja{c}.ImportComments(ctx, 5)
	if err != nil || len(got) != pages+2 || got[pages].ID != pages+1 || got[pages+1].ID != pages+2 {
		t.Fatalf("ImportComments = %d comments, %v", len(got), err)
	}
	if tail := reads[len(reads)-4:]; !reflect.DeepEqual(tail, []string{"31/", "31/1", "32/1", "33/1"}) {
		t.Fatalf("last reads %v", tail)
	}
}

// TestVikunjaImportCommentsCeiling: a listing that never ends is Invalid.
func TestVikunjaImportCommentsCeiling(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		n := 0
		fmt.Sscan(r.URL.Query().Get("page"), &n)
		items := make([]string, TaskPageSize)
		for i := range items {
			items[i] = commentJSON(n*TaskPageSize+i, "c")
		}
		fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	})
	if _, err := (Vikunja{c}).ImportComments(ctx, 5); ClassOf(err) != Invalid {
		t.Fatalf("endless comments: %v", err)
	}
}

func TestVikunjaStreamAttachment(t *testing.T) {
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tasks/5/attachments/3" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/png")
		fmt.Fprint(w, "PNGDATA")
	})
	var got, typ string
	err := Vikunja{c}.StreamAttachment(ctx, 5, 3, func(body io.Reader, contentType string) error {
		b, err := io.ReadAll(body)
		got, typ = string(b), contentType
		return err
	})
	if err != nil || got != "PNGDATA" || typ != "image/png" || !reflect.DeepEqual(o.results, []string{"vikunja/ok"}) {
		t.Fatalf("StreamAttachment = %q %q %v, observed %v", got, typ, err, o.results)
	}
}

// TestVikunjaStreamAttachmentErrors: the reader's own error comes back as
// it is, unobserved; a status failure is classified before read runs.
func TestVikunjaStreamAttachmentErrors(t *testing.T) {
	status := http.StatusOK
	c, o := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, "x")
	})
	mine := errors.New("too large")
	err := Vikunja{c}.StreamAttachment(ctx, 5, 3, func(io.Reader, string) error { return mine })
	if !errors.Is(err, mine) || len(o.results) != 0 {
		t.Fatalf("reader error = %v, observed %v", err, o.results)
	}
	status = http.StatusNotFound
	called := false
	err = Vikunja{c}.StreamAttachment(ctx, 5, 3, func(io.Reader, string) error { called = true; return nil })
	if ClassOf(err) != NotFound || called {
		t.Fatalf("404 = %v, read called %v", err, called)
	}
	if err := (Vikunja{c}).StreamAttachment(ctx, 0, 3, nil); ClassOf(err) != Invalid {
		t.Fatalf("task 0: %v", err)
	}
}
