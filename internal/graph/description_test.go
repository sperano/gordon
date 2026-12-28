package graph_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// descriptionStore holds task 1 with an imported HTML description, task 2
// with none, task 3 archived, task 4 running, task 5 with a plan revision
// and task 6 with a plan asked for (both in the backlog).
func descriptionStore() *graphtest.Store {
	v := view(1, store.StatusBacklog, 0)
	html := "<p>imported</p>"
	v.Description, v.DescriptionFormat = &html, store.FormatHTML
	archived := view(3, store.StatusDone, 0)
	archived.Archived = true
	return &graphtest.Store{
		Views: []store.TaskView{v, view(2, store.StatusBacklog, 0), archived, view(4, store.StatusRunning, 0),
			view(5, store.StatusBacklog, 0), view(6, store.StatusBacklog, 0)},
		Plans: map[int64]store.TaskPlan{
			5: {Revisions: make([]store.PlanRevisionRecord, 1)},
			6: {Planning: &store.PlanningRecord{State: "failed"}},
		},
	}
}

// runOwner executes query with a resolver whose owner is eric.
func runOwner(t *testing.T, s graph.Store, query string) answer {
	t.Helper()
	return runResolver(t, &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric"}, query)
}

// TestDescriptionFormat: a task reads its description's format, HTML for
// an imported one and for a task with none.
func TestDescriptionFormat(t *testing.T) {
	s := descriptionStore()
	wantData(t, run(t, s, `{ a: task(id: 1) { description descriptionFormat } b: task(id: 2) { description descriptionFormat } }`),
		`{"a":{"description":"\u003cp\u003eimported\u003c/p\u003e","descriptionFormat":"HTML"},
			"b":{"description":null,"descriptionFormat":"HTML"}}`)
}

// TestEditDescription: the edit writes the Markdown as the owner and
// answers the task with it; an edit to the same text changes nothing.
func TestEditDescription(t *testing.T) {
	s := descriptionStore()
	q := `mutation { editDescription(id: 1, description: "Do *it*") { id description descriptionFormat } }`
	want := `{"editDescription":{"id":"1","description":"Do *it*","descriptionFormat":"MARKDOWN"}}`
	wantData(t, runOwner(t, s, q), want)
	wantData(t, runOwner(t, s, q), want)
	if !reflect.DeepEqual(s.Editors, []string{"eric"}) {
		t.Fatalf("editors %v, want [eric]: one change", s.Editors)
	}
	wantData(t, runOwner(t, s, `mutation { editDescription(id: 2, description: "") { description descriptionFormat } }`),
		`{"editDescription":{"description":"","descriptionFormat":"MARKDOWN"}}`)
}

// TestEditDescriptionRefusals: an edit of no task, of an archived one, of
// one started or planned, of
// a bad id or with a text a command's description would refuse writes
// nothing.
func TestEditDescriptionRefusals(t *testing.T) {
	cases := []struct{ name, args, msg string }{
		{"no task", `id: 9, description: "x"`, graph.ErrNoTask.Error()},
		{"archived", `id: 3, description: "x"`, graph.ErrDescriptionArchived.Error()},
		{"started", `id: 4, description: "x"`, graph.ErrDescriptionLocked.Error()},
		{"plan proposed", `id: 5, description: "x"`, graph.ErrDescriptionLocked.Error()},
		{"plan asked for", `id: 6, description: "x"`, graph.ErrDescriptionLocked.Error()},
		{"bad id", `id: 0, description: "x"`, graph.ErrBadID.Error()},
		{"too long", `id: 1, description: "` + strings.Repeat("a", event.MaxSubtaskDescText+1) + `"`,
			"bad command: malformed delivery: description is over 16384 bytes"},
		{"NUL", `id: 1, description: "a\u0000b"`,
			"bad command: malformed delivery: description must be UTF-8 text without NUL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := descriptionStore()
			wantError(t, runOwner(t, s, `mutation { editDescription(`+c.args+`) { id } }`), c.msg, "null")
			if len(s.Editors) != 0 {
				t.Fatalf("editors %v, want none", s.Editors)
			}
		})
	}
}

// TestEditDescriptionStoreFailure: a failed write answers its error.
func TestEditDescriptionStoreFailure(t *testing.T) {
	s := descriptionStore()
	s.Fail = map[string]error{"EditTaskDescription": errors.New("db down")}
	wantError(t, runOwner(t, s, `mutation { editDescription(id: 1, description: "x") { id } }`), "db down", "null")
}
