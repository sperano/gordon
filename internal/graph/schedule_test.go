package graph_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// runParallel executes query against s with project gordon parallel.
func runParallel(t *testing.T, s graph.Store, query string) answer {
	t.Helper()
	routing := testRouting()
	routing.Projects[0].ParallelSubtasks = true // gordon
	r := &graph.Resolver{Store: s, Routing: routing}
	srv := handler.New(graph.NewExecutableSchema(graph.NewConfig(r)))
	srv.AddTransport(transport.POST{})
	body, _ := json.Marshal(map[string]string{"query": query})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var a answer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("answer %q: %v", rec.Body.String(), err)
	}
	return a
}

// scheduleQuery reads task 1's schedule.
const scheduleQuery = `{ taskGraph(id: 1) { schedule { parallel slots { slots used } nodes { task state waitingOn } } } }`

// TestTaskGraphSchedule pins each subtask's scheduler state from the
// ledger: closed is finished, started is in flight, a member of a
// blocked-by cycle among open subtasks is on a cycle, one waiting for an
// open sibling is blocked (a finished blocker blocks nothing), any other
// is ready; with the project's mode and slot use.
func TestTaskGraphSchedule(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusDone, 0),
		view(3, store.StatusReview, 0), view(4, store.StatusBacklog, 0), view(5, store.StatusBacklog, 0),
		view(6, store.StatusBacklog, 0), view(7, store.StatusBacklog, 0), view(8, store.StatusWontDo, 0),
		view(9, store.StatusReadyToMerge, 0)},
		Slots: map[string]store.SlotUse{"gordon": {Slots: 3, Used: 1}}}
	for id := int64(2); id <= 9; id++ {
		s.Relations = append(s.Relations, store.TaskRelation{Task: id, Kind: store.RelationParent, Other: 1})
	}
	s.Relations = append(s.Relations, store.TaskRelation{Task: 4, Kind: store.RelationBlockedBy, Other: 2},
		store.TaskRelation{Task: 5, Kind: store.RelationBlockedBy, Other: 3},
		store.TaskRelation{Task: 6, Kind: store.RelationBlockedBy, Other: 7},
		store.TaskRelation{Task: 7, Kind: store.RelationBlockedBy, Other: 6},
		store.TaskRelation{Task: 5, Kind: store.RelationBlockedBy, Other: 8})
	wantData(t, runParallel(t, s, scheduleQuery), `{"taskGraph":{"schedule":{"parallel":true,"slots":{"slots":3,"used":1},
		"nodes":[{"task":"2","state":"FINISHED","waitingOn":[]},{"task":"3","state":"IN_FLIGHT","waitingOn":[]},
		{"task":"4","state":"READY","waitingOn":[]},{"task":"5","state":"BLOCKED","waitingOn":["3"]},
		{"task":"6","state":"CYCLE","waitingOn":["7"]},{"task":"7","state":"CYCLE","waitingOn":["6"]},
		{"task":"8","state":"FINISHED","waitingOn":[]},{"task":"9","state":"IN_FLIGHT","waitingOn":[]}]}}}`)
}

// TestTaskGraphScheduleOfASequentialProject: a project not parallel
// says so, and a task without subtasks has no nodes.
func TestTaskGraphScheduleOfASequentialProject(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantData(t, run(t, s, scheduleQuery),
		`{"taskGraph":{"schedule":{"parallel":false,"slots":{"slots":0,"used":0},"nodes":[]}}}`)
}

// TestTaskGraphFlagsOverlappingPullRequests pins the overlap flag: two
// subtasks whose open pull requests share a file name each other, one
// changing other files names none.
func TestTaskGraphFlagsOverlappingPullRequests(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusReview, 0),
		view(3, store.StatusReview, 0), view(4, store.StatusReview, 0)},
		PRFiles: map[int64][]string{1002: {"a.go", "b.go"}, 1003: {"b.go"}, 1004: {"c.go"}}}
	for id := int64(2); id <= 4; id++ {
		s.Relations = append(s.Relations, store.TaskRelation{Task: id, Kind: store.RelationParent, Other: 1})
	}
	wantData(t, run(t, s, `{ taskGraph(id: 1) { schedule { nodes { task overlapsWith } } } }`),
		`{"taskGraph":{"schedule":{"nodes":[{"task":"2","overlapsWith":["3"]},{"task":"3","overlapsWith":["2"]},
		{"task":"4","overlapsWith":[]}]}}}`)
}
