package graph_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// markStore has a task in each of gordon, vigie and wiki.
func markStore() *graphtest.Store {
	vigie, wiki := view(2, store.StatusRunning, 0), view(3, store.StatusRunning, 0)
	vigie.Row.Project, wiki.Row.Project = "vigie", "wiki"
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), vigie, wiki}}
}

func ownerResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric"}
}

func TestProjectListHasTheMarksInTheStoresOrder(t *testing.T) {
	s := markStore()
	s.Marks = map[string]store.ProjectMark{"wiki": {Favorite: true, Color: "teal"}, "gordon": {Archived: true}}
	wantData(t, run(t, s, `{ projectList { name favorite archived color } }`),
		`{"projectList":[{"name":"wiki","favorite":true,"archived":false,"color":"teal"},
		{"name":"vigie","favorite":false,"archived":false,"color":""},
		{"name":"gordon","favorite":false,"archived":true,"color":""}]}`)
}

func TestProjectListHasTheConfiguredProjectsWithoutTasks(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Marks: map[string]store.ProjectMark{"wiki": {Archived: true}}}
	wantData(t, run(t, s, `{ projectList { name archived } }`),
		`{"projectList":[{"name":"gordon","archived":false},{"name":"wiki","archived":true}]}`)
}

func TestMarkingAConfiguredProjectWithoutTasksMarksIt(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantData(t, runResolver(t, ownerResolver(s), `mutation { setProjectFavorite(project: "wiki", favorite: true) { name favorite } }`),
		`{"setProjectFavorite":{"name":"wiki","favorite":true}}`)
	if !s.Marks["wiki"].Favorite {
		t.Errorf("marks = %v, want wiki a favorite", s.Marks)
	}
}

func TestProjectListFailureIsAnError(t *testing.T) {
	s := markStore()
	s.Fail = map[string]error{"ProjectMarks": errors.New("connection refused")}
	wantError(t, run(t, s, `{ projectList { name } }`), "connection refused", `null`)
}

func TestSetProjectFavoriteMarksItAsTheOwner(t *testing.T) {
	s := markStore()
	r := ownerResolver(s)
	wantData(t, runResolver(t, r, `mutation { setProjectFavorite(project: "vigie", favorite: true) { name favorite archived } }`),
		`{"setProjectFavorite":{"name":"vigie","favorite":true,"archived":false}}`)
	wantData(t, runResolver(t, r, `mutation { setProjectFavorite(project: "vigie", favorite: false) { favorite } }`),
		`{"setProjectFavorite":{"favorite":false}}`)
	if !slices.Equal(s.Markers, []string{"eric", "eric"}) {
		t.Errorf("marked by %v, want the owner twice", s.Markers)
	}
}

func TestSetProjectArchivedKeepsTheFavorite(t *testing.T) {
	s := markStore()
	s.Marks = map[string]store.ProjectMark{"wiki": {Project: "wiki", Favorite: true}}
	r := ownerResolver(s)
	wantData(t, runResolver(t, r, `mutation { setProjectArchived(project: "wiki", archived: true) { name favorite archived } }`),
		`{"setProjectArchived":{"name":"wiki","favorite":true,"archived":true}}`)
	wantData(t, runResolver(t, r, `mutation { setProjectArchived(project: "wiki", archived: false) { favorite archived } }`),
		`{"setProjectArchived":{"favorite":true,"archived":false}}`)
}

func TestMarkingAProjectWithoutTasksIsRefused(t *testing.T) {
	for _, m := range []string{`setProjectFavorite(project: "courge", favorite: true)`,
		`setProjectArchived(project: "courge", archived: true)`} {
		s := markStore()
		wantError(t, runResolver(t, ownerResolver(s), `mutation { `+m+` { name } }`),
			"no such project", `null`)
		if len(s.Marks) != 0 {
			t.Errorf("%s stored %v", m, s.Marks)
		}
	}
}

func TestMarkingAnEmptyProjectIsRefusedUnread(t *testing.T) {
	for _, m := range []string{`setProjectFavorite(project: "", favorite: true)`,
		`setProjectArchived(project: "", archived: true)`} {
		s := markStore()
		wantError(t, runResolver(t, ownerResolver(s), `mutation { `+m+` { name } }`), graph.ErrBadProject.Error(), `null`)
		if s.Reads["MarkProject"] != 0 {
			t.Errorf("%s: MarkProject called %d times, want 0", m, s.Reads["MarkProject"])
		}
	}
}

func TestMarkFailureIsAnError(t *testing.T) {
	s := markStore()
	s.Fail = map[string]error{"MarkProject": errors.New("connection refused")}
	wantError(t, runResolver(t, ownerResolver(s), `mutation { setProjectArchived(project: "wiki", archived: true) { name } }`),
		"connection refused", `null`)
}

func TestEveryProjectBoardLeavesArchivedProjectsOut(t *testing.T) {
	s := markStore()
	s.Marks = map[string]store.ProjectMark{"vigie": {Archived: true}}
	wantData(t, run(t, s, `{ board { columns { status tasks { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","tasks":[]},{"status":"QUEUED","tasks":[]},
		{"status":"RUNNING","tasks":[{"id":"3"},{"id":"1"}]},{"status":"WAITING_ON_YOU","tasks":[]},
		{"status":"REVIEW","tasks":[]},{"status":"READY_TO_MERGE","tasks":[]},{"status":"DONE","tasks":[]},{"status":"WONT_DO","tasks":[]}]}}`)
	wantData(t, run(t, s, `{ board(project: "vigie") { columns { status tasks { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","tasks":[]},{"status":"QUEUED","tasks":[]},
		{"status":"RUNNING","tasks":[{"id":"2"}]},{"status":"WAITING_ON_YOU","tasks":[]},
		{"status":"REVIEW","tasks":[]},{"status":"READY_TO_MERGE","tasks":[]},{"status":"DONE","tasks":[]},{"status":"WONT_DO","tasks":[]}]}}`)
}
