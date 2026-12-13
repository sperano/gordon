package graph_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// livePodRuns are a task's runs: two not finished, one finished.
func livePodRuns() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		Runs: map[int64][]store.RunView{1001: {
			{Name: "grdn-1-impl", Family: "task-implement", State: "active", Generation: 1, CreatedAt: created,
				UpdatedAt: created},
			{Name: "grdn-1-submitting", Family: "task-followup", State: "submitting", Generation: 1,
				CreatedAt: created, UpdatedAt: created},
			{Name: "grdn-1-review", Family: "pr-review", State: "finished", Generation: 1, CreatedAt: created,
				UpdatedAt: created}}}}
}

const runPodQuery = `{ task(id: 1) { runs { name pod } } }`

// TestRunPodNamesALiveRunsPod: the runs not finished are looked up, and
// each found answers its pod; a finished run is not asked for and
// answers null even when a pod of its name is read.
func TestRunPodNamesALiveRunsPod(t *testing.T) {
	var asked [][]string
	p := fakePods{runPods: map[string]string{"grdn-1-impl": "grdn-1-impl-x2k9p", "grdn-1-review": "stale"},
		asked: &asked}
	a := runResolver(t, &graph.Resolver{Store: livePodRuns(), Routing: testRouting(), Pods: p}, runPodQuery)
	wantData(t, a, `{"task":{"runs":[{"name":"grdn-1-impl","pod":"grdn-1-impl-x2k9p"},
		{"name":"grdn-1-review","pod":null},{"name":"grdn-1-submitting","pod":null}]}}`)
	if want := [][]string{{"grdn-1-impl", "grdn-1-submitting"}}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
}

// TestRunPodNullWithoutPods: without a pod reader, or when its read
// fails, every run answers a null pod and the runs are still answered.
func TestRunPodNullWithoutPods(t *testing.T) {
	want := `{"task":{"runs":[{"name":"grdn-1-impl","pod":null},{"name":"grdn-1-review","pod":null},
		{"name":"grdn-1-submitting","pod":null}]}}`
	wantData(t, runResolver(t, &graph.Resolver{Store: livePodRuns(), Routing: testRouting()}, runPodQuery), want)
	failing := fakePods{runPods: map[string]string{"grdn-1-impl": "p"}, err: errors.New("forbidden")}
	wantData(t, runResolver(t, &graph.Resolver{Store: livePodRuns(), Routing: testRouting(), Pods: failing},
		runPodQuery), want)
}

// TestRunPodOfFinishedRunsListsNothing: a task whose runs all finished
// reads no pods.
func TestRunPodOfFinishedRunsListsNothing(t *testing.T) {
	var asked [][]string
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		Runs: map[int64][]store.RunView{1001: {{Name: "grdn-1-review", Family: "pr-review", State: "finished",
			Generation: 1, CreatedAt: created, UpdatedAt: created}}}}
	a := runResolver(t, &graph.Resolver{Store: s, Routing: testRouting(), Pods: fakePods{asked: &asked}}, runPodQuery)
	wantData(t, a, `{"task":{"runs":[{"name":"grdn-1-review","pod":null}]}}`)
	if len(asked) != 0 {
		t.Fatalf("asked %v, want no read", asked)
	}
}
