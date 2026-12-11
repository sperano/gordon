package upstream

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestVikunjaTaskRelations(t *testing.T) {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":4,"project_id":3,"index":12,"related_tasks":{
			"blocked":[{"id":9,"project_id":136,"title":"B","done":false}],
			"blocking":[{"id":10,"project_id":3,"done":true}],
			"subtask":[{"id":11,"project_id":3,"index":1,"done":false}],
			"parenttask":[{"id":12,"project_id":3,"done":false}],
			"related":[{"id":13}]}}`)
	})
	got, err := Vikunja{c}.Task(ctx, 4)
	want := event.Relations{
		BlockedBy: []event.Related{{ID: 9, ProjectID: 136, Title: "B"}},
		Blocking:  []event.Related{{ID: 10, ProjectID: 3, Done: true}},
		Subtasks:  []event.Related{{ID: 11, ProjectID: 3, Index: 1}},
		Parents:   []event.Related{{ID: 12, ProjectID: 3}},
		Related:   []event.Related{{ID: 13}},
	}
	if err != nil || got.Index != 12 || !reflect.DeepEqual(got.Relations, want) {
		t.Fatalf("Task = %+v, %v; want relations %+v", got, err, want)
	}
	if open := got.OpenBlockers(); len(open) != 1 || open[0].ID != 9 {
		t.Fatalf("open blockers %+v", open)
	}
}

func TestVikunjaTasksListing(t *testing.T) {
	var queries []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		switch r.URL.Query().Get("page") {
		case "1":
			var items []string
			for i := range TaskPageSize {
				items = append(items, fmt.Sprintf(`{"id":%d,"project_id":3}`, i+1))
			}
			fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
		case "2":
			fmt.Fprint(w, `[{"id":51,"project_id":3,"buckets":[{"id":2,"title":"Doing"}]}]`)
		case "3":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("page %s read", r.URL.Query().Get("page"))
		}
	})
	got, err := Vikunja{c}.Tasks(ctx, "done = false && project in 3")
	if err != nil || len(got) != TaskPageSize+1 {
		t.Fatalf("Tasks = %d tasks, %v", len(got), err)
	}
	if last := got[TaskPageSize]; last.ID != 51 || !last.InBucket("Doing") {
		t.Fatalf("listed task %+v, want 51 in Doing", last)
	}
	if !strings.Contains(queries[0], "expand=buckets&filter=done+%3D+false") || strings.Contains(queries[0], "comments") {
		t.Fatalf("query %q, want the buckets expanded, no comments", queries[0])
	}
}

// pagedTasks serves pages of size tasks each, numbered from 1, up to
// pages pages, then empty pages; it counts the pages read.
func pagedTasks(t *testing.T, size, pages int, read *int) Vikunja {
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		*read++
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var items []string
		for i := range size {
			if page <= pages {
				items = append(items, fmt.Sprintf(`{"id":%d,"project_id":3}`, (page-1)*size+i+1))
			}
		}
		fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	})
	return Vikunja{c}
}

func TestVikunjaTasksServerPageCapBelowOurs(t *testing.T) {
	const serverPage, serverPages = 10, 3
	read := 0
	got, err := pagedTasks(t, serverPage, serverPages, &read).Tasks(ctx, "done = false")
	if err != nil || len(got) != serverPage*serverPages || read != serverPages+1 {
		t.Fatalf("Tasks = %d tasks in %d reads, %v; want %d in %d", len(got), read, err, serverPage*serverPages, serverPages+1)
	}
}

func TestVikunjaTasksExactlyAtTheCap(t *testing.T) {
	read := 0
	got, err := pagedTasks(t, TaskPageSize, maxTaskPages, &read).Tasks(ctx, "done = false")
	if err != nil || len(got) != TaskPageSize*maxTaskPages {
		t.Fatalf("Tasks = %d tasks, %v; want %d", len(got), err, TaskPageSize*maxTaskPages)
	}
}

func TestVikunjaTasksOverTheCap(t *testing.T) {
	read := 0
	_, err := pagedTasks(t, TaskPageSize, maxTaskPages+1, &read).Tasks(ctx, "done = false")
	if err == nil || err.Error() != fmt.Sprintf("vikunja: invalid: more than %d task pages", maxTaskPages) {
		t.Fatalf("Tasks over the cap: %v", err)
	}
}

func TestVikunjaSearchTasks(t *testing.T) {
	var queries []string
	c, _ := client(t, ProviderVikunja, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `[{"id":7,"project_id":3,"description":"<p>a/Job/b/Error</p>","labels":[{"title":"cluster-triage"}]}]`)
			return
		}
		fmt.Fprint(w, `[]`)
	})
	got, err := Vikunja{c}.SearchTasks(ctx, "a/Job/b/Error", "done = false || done = true")
	if err != nil || len(got) != 1 || got[0].ID != 7 || got[0].Description != "<p>a/Job/b/Error</p>" ||
		!reflect.DeepEqual(got[0].Labels, []string{"cluster-triage"}) {
		t.Fatalf("SearchTasks = %+v, %v", got, err)
	}
	want := "expand=buckets&filter=done+%3D+false+%7C%7C+done+%3D+true&page=1&per_page=50&s=a%2FJob%2Fb%2FError"
	if len(queries) != 2 || queries[0] != want {
		t.Fatalf("queries %q, want first %q", queries, want)
	}
}
