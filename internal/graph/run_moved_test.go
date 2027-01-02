package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestRunMovedAnswersItsProject: a finished run submitted in a project
// other than its task's current one (gordon) is moved; one in gordon, a
// live one elsewhere and one with no project recorded are not.
func TestRunMovedAnswersItsProject(t *testing.T) {
	run := func(name, project, state string) store.RunView {
		return store.RunView{Name: name, Family: "task-implement", Project: project, State: state, Generation: 1,
			CreatedAt: created, UpdatedAt: created}
	}
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 0)},
		Runs: map[int64][]store.RunView{1: {
			run("grdn-1-a", "wiki", "finished"),
			run("grdn-1-b", "gordon", "finished"),
			run("grdn-1-c", "wiki", "active"),
			run("grdn-1-d", "", "finished")}}}
	a := runResolver(t, &graph.Resolver{Store: s, Routing: testRouting()},
		`{ task(id: 1) { runs { name moved } } }`)
	wantData(t, a, `{"task":{"runs":[{"name":"grdn-1-a","moved":true},{"name":"grdn-1-b","moved":false},
		{"name":"grdn-1-c","moved":false},{"name":"grdn-1-d","moved":false}]}}`)
}
