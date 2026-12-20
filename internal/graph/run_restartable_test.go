package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestRunRestartableAnswersItsFamily: a run answers restartable for a
// family a restart submits again (route.RestartFamilies), false for
// another.
func TestRunRestartableAnswersItsFamily(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		Runs: map[int64][]store.RunView{1001: {
			{Name: "grdn-1-impl", Family: "task-implement", State: "finished", Generation: 1, CreatedAt: created,
				UpdatedAt: created},
			{Name: "grdn-1-steps", Family: "post-merge-steps", State: "finished", Generation: 1,
				CreatedAt: created, UpdatedAt: created}}}}
	a := runResolver(t, &graph.Resolver{Store: s, Routing: testRouting()},
		`{ task(id: 1) { runs { name restartable } } }`)
	wantData(t, a, `{"task":{"runs":[{"name":"grdn-1-impl","restartable":true},
		{"name":"grdn-1-steps","restartable":false}]}}`)
}
