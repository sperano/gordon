package lifecycle

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSearchesPageThrough: a label or a user past the first page of
// matches is found, and one on no page is reported missing.
func TestSearchesPageThrough(t *testing.T) {
	f := newFake(t)
	f.board()
	for i := range commentsPageSize + 1 {
		f.labels = append(f.labels, Label{ID: int64(100 + i), Title: fmt.Sprintf("x-in progress-%d", i)})
		f.users[3] = append(f.users[3], User{ID: int64(100 + i), Username: fmt.Sprintf("x-eric-%d", i)})
	}
	f.labels = append(f.labels, Label{ID: 999, Title: "progress"})
	f.users[3] = append(f.users[3], User{ID: 999, Username: "eri"})
	w := f.writer()
	if id, ok, err := w.LabelID(ctx, "progress"); err != nil || !ok || id != 999 {
		t.Errorf("LabelID past the first page: %d, %v, %v", id, ok, err)
	}
	if id, ok, err := w.ProjectUser(ctx, 3, "eri"); err != nil || !ok || id != 999 {
		t.Errorf("ProjectUser past the first page: %d, %v, %v", id, ok, err)
	}
	if id, ok, err := w.LabelID(ctx, "gres"); err != nil || ok {
		t.Errorf("LabelID of no label: %d, %v, %v", id, ok, err)
	}
	if id, ok, err := w.ProjectUser(ctx, 3, "ri"); err != nil || ok {
		t.Errorf("ProjectUser of no user: %d, %v, %v", id, ok, err)
	}
}

// TestSearchEndsWhenThePageRepeats: a server that ignores the page
// parameter serves the same full page again; the search stops there
// instead of reading maxSearchPages pages.
func TestSearchEndsWhenThePageRepeats(t *testing.T) {
	page := make([]Label, commentsPageSize)
	for i := range page {
		page[i] = Label{ID: int64(i + 1), Title: fmt.Sprintf("x-%d", i)}
	}
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		json.NewEncoder(w).Encode(page) //nolint:errcheck // test server
	}))
	defer srv.Close()
	w := &Writer{BaseURL: srv.URL, Authorization: "Bearer t", HTTP: srv.Client()}
	if id, ok, err := w.LabelID(ctx, "y"); err != nil || ok || requests != 2 {
		t.Errorf("LabelID: %d, %v, %v after %d requests, want not found after 2", id, ok, err, requests)
	}
}

// projectTasks puts n tasks of project 3 from id first, done or not.
func projectTasks(f *fakeVikunja, first int64, n int, done bool) {
	for i := range int64(n) {
		f.put(Task{ID: first + i, ProjectID: 3, Done: done})
	}
}

// visitAll records the ids ProjectTasks visits, stopping at stop.
func visitAll(w *Writer, done bool, stop int64) ([]int64, error) {
	var ids []int64
	err := w.ProjectTasks(ctx, 3, done, func(t Task) bool {
		ids = append(ids, t.ID)
		return t.ID == stop
	})
	return ids, err
}

// TestProjectTasksPagesNewestFirst: the listing reads past the first
// page, newest first, only the asked state, and stops where visit says.
func TestProjectTasksPagesNewestFirst(t *testing.T) {
	f := newFake(t)
	projectTasks(f, 100, commentsPageSize+10, false)
	projectTasks(f, 500, 3, true)
	ids, err := visitAll(f.writer(), false, 0)
	if err != nil || len(ids) != commentsPageSize+10 || ids[0] != 159 || ids[len(ids)-1] != 100 {
		t.Fatalf("undone: %v, %v, want 159 down to 100", ids, err)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] != ids[i-1]-1 {
			t.Fatalf("undone order %v", ids)
		}
	}
	if ids, err := visitAll(f.writer(), false, 105); err != nil || len(ids) != 55 || ids[54] != 105 {
		t.Fatalf("stopped: %v, %v, want 159 down to 105", ids, err)
	}
	if ids, err := visitAll(f.writer(), true, 0); err != nil || fmt.Sprint(ids) != "[502 501 500]" {
		t.Fatalf("done: %v, %v", ids, err)
	}
}

// TestProjectTasksPageCap: a listing still full after maxSearchPages
// pages is ErrTaskPages; one whose page repeats stops without error.
func TestProjectTasksPageCap(t *testing.T) {
	f := newFake(t)
	projectTasks(f, 1, maxSearchPages*commentsPageSize, true)
	if ids, err := visitAll(f.writer(), true, 0); !errors.Is(err, ErrTaskPages) || len(ids) != maxSearchPages*commentsPageSize {
		t.Fatalf("%d visited, %v, want all then ErrTaskPages", len(ids), err)
	}
	f.repeatTaskPages = true
	if ids, err := visitAll(f.writer(), true, 0); err != nil || len(ids) != commentsPageSize {
		t.Fatalf("repeated page: %d visited, %v, want one page", len(ids), err)
	}
}

// TestUnassign: the user is taken off; a task already gone is no error.
func TestUnassign(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 7, Username: "claude-opus"}, {ID: 9, Username: "gpt-sol"}}})
	w := f.writer()
	if err := w.Unassign(ctx, 5, 9); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5).Assignees; len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("assignees %+v", got)
	}
	if err := w.Unassign(ctx, 6, 9); err != nil {
		t.Fatalf("Unassign of a gone task = %v, want nil", err)
	}
}
