package graph_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// tagStore holds task 1 without tags, task 2 tagged web and api, task 3
// archived, task 4 deleted and tagged web.
func tagStore() *graphtest.Store {
	tagged := view(2, store.StatusBacklog, 1)
	tagged.Tags = []store.TaskTag{{Name: "api", Color: "#000001"}, {Name: "web", Color: "#000002"}}
	archived := view(3, store.StatusDone, 2)
	archived.Archived = true
	deleted := view(4, store.StatusBacklog, 3)
	deleted.Deleted, deleted.Tags = true, []store.TaskTag{{Name: "web", Color: "#000002"}}
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), tagged, archived, deleted},
		TagColors: map[string]string{"api": "#000001", "web": "#000002"}}
}

// TestTaskTagsRead: a task and its summaries read their tags by name, an
// empty list without any.
func TestTaskTagsRead(t *testing.T) {
	wantData(t, run(t, tagStore(), `{ a: task(id: 1) { tags { name color } } b: task(id: 2) { tags { name color } }
		board { columns { tasks { id tags { name } } } } }`),
		`{"a":{"tags":[]},"b":{"tags":[{"name":"api","color":"#000001"},{"name":"web","color":"#000002"}]},`+
			`"board":{"columns":[{"tasks":[{"id":"2","tags":[{"name":"api"},{"name":"web"}]},{"id":"1","tags":[]}]},`+
			`{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[{"id":"3","tags":[]}]},{"tasks":[]}]}}`)
}

// TestTagsQuery: every tag, by name, counting the tasks not deleted.
func TestTagsQuery(t *testing.T) {
	wantData(t, run(t, tagStore(), `{ tags { name color tasks } }`),
		`{"tags":[{"name":"api","color":"#000001","tasks":1},{"name":"web","color":"#000002","tasks":1}]}`)
}

// TestSetTags: the names are stored normalized, a new one in the next
// preset colour, and the task is answered with them, marked changed; the
// same names again leave it; an empty list clears them.
func TestSetTags(t *testing.T) {
	s := tagStore()
	s.Now = time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC)
	wantData(t, run(t, s, `mutation { setTags(id: 1, tags: [" Web ", "Infra", "web"]) { id tags { name color } } }`),
		`{"setTags":{"id":"1","tags":[{"name":"infra","color":"`+store.ColorPresets[2]+`"},`+
			`{"name":"web","color":"#000002"}]}}`)
	if !s.Views[0].UpdatedAt.Equal(s.Now) {
		t.Fatalf("updated at %v, want %v", s.Views[0].UpdatedAt, s.Now)
	}
	marked := s.Views[0].UpdatedAt
	s.Now = s.Now.Add(time.Hour)
	wantData(t, run(t, s, `mutation { setTags(id: 1, tags: ["web", "infra"]) { id } }`), `{"setTags":{"id":"1"}}`)
	if !s.Views[0].UpdatedAt.Equal(marked) {
		t.Fatalf("no change: updated at %v, want %v", s.Views[0].UpdatedAt, marked)
	}
	wantData(t, run(t, s, `mutation { setTags(id: 2, tags: []) { tags { name } } }`), `{"setTags":{"tags":[]}}`)
	if s.Views[1].Tags != nil {
		t.Fatalf("cleared tags %v, want none", s.Views[1].Tags)
	}
}

// TestSetTagsRefusals: a bad id, a missing task, an archived one, a bad
// name and too many tags are refused and change nothing.
func TestSetTagsRefusals(t *testing.T) {
	eleven := `["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"]`
	for _, c := range []struct {
		name, args, msg string
	}{
		{"bad id", `id: 0, tags: ["web"]`, graph.ErrBadID.Error()},
		{"no task", `id: 9, tags: ["web"]`, graph.ErrNoTask.Error()},
		{"archived", `id: 3, tags: ["web"]`, graph.ErrDescriptionArchived.Error()},
		{"bad name", `id: 1, tags: ["a,b"]`, store.ErrBadTag.Error()},
		{"too many", `id: 1, tags: ` + eleven, store.ErrTooManyTags.Error()},
	} {
		s := tagStore()
		wantError(t, run(t, s, `mutation { setTags(`+c.args+`) { id } }`), c.msg, `null`)
		if s.Views[0].Tags != nil || s.Views[2].Tags != nil || len(s.TagColors) != 2 {
			t.Errorf("%s: tags changed: %v, %v, %v", c.name, s.Views[0].Tags, s.Views[2].Tags, s.TagColors)
		}
	}
}

// TestUpdateTag: a rename and recolour reach every task carrying the
// tag, and a rename with no colour (omitted or null) keeps the tag's.
// A clash, a missing tag and a bad colour are refused. The edit is
// checked before the tag's existence, as the store checks it, and a bad
// old name counts as no tag.
func TestUpdateTag(t *testing.T) {
	s := tagStore()
	wantData(t, run(t, s, `mutation { updateTag(name: "web", newName: "Front", color: "#abcdef") { name color tasks } }`),
		`{"updateTag":{"name":"front","color":"#abcdef","tasks":1}}`)
	want := []store.TaskTag{{Name: "api", Color: "#000001"}, {Name: "front", Color: "#abcdef"}}
	if !slices.Equal(s.Views[1].Tags, want) {
		t.Fatalf("task's tags %v, want %v", s.Views[1].Tags, want)
	}
	wantData(t, run(t, s, `mutation { updateTag(name: "front", newName: "ui") { name color tasks } }`),
		`{"updateTag":{"name":"ui","color":"#abcdef","tasks":1}}`)
	wantData(t, run(t, s, `mutation { updateTag(name: "ui", newName: "ui", color: null) { name color } }`),
		`{"updateTag":{"name":"ui","color":"#abcdef"}}`)
	for _, c := range []struct{ args, msg string }{
		{`name: "api", newName: "ui", color: "#000000"`, store.ErrTagExists.Error()},
		{`name: "nope", newName: "x", color: "#000000"`, store.ErrNoTag.Error()},
		{`name: "api", newName: "api", color: "red"`, store.ErrBadTagColor.Error()},
		{`name: "nope", newName: "x", color: "red"`, store.ErrBadTagColor.Error()},
		{`name: "nope", newName: "a,b", color: "#000000"`, store.ErrBadTag.Error()},
		{`name: ",", newName: "a,b", color: "red"`, store.ErrNoTag.Error()},
	} {
		wantError(t, run(t, s, `mutation { updateTag(`+c.args+`) { name } }`), c.msg, `null`)
	}
}

// TestDeleteTag: deleting a tag takes it off its tasks, the deleted one
// too; deleting one
// that is not there answers false.
func TestDeleteTag(t *testing.T) {
	s := tagStore()
	wantData(t, run(t, s, `mutation { a: deleteTag(name: "web") b: deleteTag(name: "web") }`),
		`{"a":true,"b":false}`)
	if want := []store.TaskTag{{Name: "api", Color: "#000001"}}; !slices.Equal(s.Views[1].Tags, want) {
		t.Fatalf("task's tags %v, want %v", s.Views[1].Tags, want)
	}
	if len(s.Views[3].Tags) != 0 {
		t.Fatalf("deleted task's tags %v, want none", s.Views[3].Tags)
	}
}

// TestTagsComplexity: the tags query weighs the most tags it reads, and
// each tag mutation a command's cost.
func TestTagsComplexity(t *testing.T) {
	cfg := graph.NewConfig(&graph.Resolver{})
	if got := cfg.Complexity.Query.Tags(3); got != 1+3+store.MaxListedTags {
		t.Errorf("tags complexity = %d, want %d", got, 1+3+store.MaxListedTags)
	}
	m := cfg.Complexity.Mutation
	for name, got := range map[string]int{
		"setTags":   m.SetTags(3, 1, nil),
		"updateTag": m.UpdateTag(3, "a", "b", nil),
		"deleteTag": m.DeleteTag(3, "a"),
	} {
		if got != 3+graph.CommandCost {
			t.Errorf("%s complexity = %d, want %d", name, got, 3+graph.CommandCost)
		}
	}
}

// TestTagFailuresAreErrors: a store failure is the field's error.
func TestTagFailuresAreErrors(t *testing.T) {
	for name, q := range map[string]string{
		"Tags":        `{ tags { name } }`,
		"SetTaskTags": `mutation { setTags(id: 1, tags: ["web"]) { id } }`,
		"UpdateTag":   `mutation { updateTag(name: "web", newName: "web", color: "#000000") { name } }`,
		"DeleteTag":   `mutation { deleteTag(name: "web") }`,
	} {
		s := tagStore()
		s.Fail = map[string]error{name: errors.New("connection refused")}
		wantError(t, run(t, s, q), "connection refused", `null`)
	}
}
