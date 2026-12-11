package graph_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

var (
	mergeA = strings.Repeat("a", 40)
	mergeB = strings.Repeat("b", 40)
	// otherMerge is another task's merge commit.
	otherMerge = strings.Repeat("c", 40)
)

// mergeBuild is a build of commit sha that absorbed the builds merged.
func mergeBuild(id, image, sha string, merged ...string) fonderie.Build {
	return fonderie.Build{ID: id, Image: image, Environment: "hollingsworth", Kind: "branch-head", Ref: "main",
		SHA: sha, State: "succeeded", RequestedBy: "github:eric", Source: "push", Attempt: 1, CreatedAt: buildAt,
		MergedIDs: merged}
}

// mergesSnapshot holds, over two queues, builds of task 1's merge
// commits (by SHA, or absorbed by a newer head's build), and builds of
// other commits.
func mergesSnapshot() *fonderie.Snapshot {
	running := mergeBuild("push-aaaaaaaaaaaa-111111", "gordon", mergeA)
	return &fonderie.Snapshot{GeneratedAt: snapAt, Queues: []fonderie.Queue{
		{Image: "gordon", Environment: "hollingsworth", Running: &running,
			Pending: []fonderie.Build{
				mergeBuild("push-dddddddddddd-111111", "gordon", strings.Repeat("d", 40),
					"push-bbbbbbbbbbbb-111111"),
				mergeBuild("push-cccccccccccc-111111", "gordon", otherMerge)},
			Finished: []fonderie.Build{
				mergeBuild("reconcile-eeeeeeeeeeee-111111", "gordon", strings.Repeat("e", 40),
					"reconcile-aaaaaaaaaaaa-111111"),
				// A manual build's id, or a head build id of another
				// commit sharing the prefix's first digits, is no match.
				mergeBuild("push-ffffffffffff-111111", "gordon", strings.Repeat("f", 40),
					"manual-aaaaaaaaaaaa-111111", "push-aaaaaaaaaaa-111111", "push-aaaaaaaaaaaab-111111")}},
		{Image: "gordon-web", Environment: "hollingsworth", Pending: []fonderie.Build{},
			Finished: []fonderie.Build{mergeBuild("push-aaaaaaaaaaaa-222222", "gordon-web", mergeA)}}}}
}

// mergesStore holds task 1 with a pull request merged as mergeA, one as
// mergeB and an open one, and task 2 with one merged as otherMerge.
func mergesStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusDone, 0), view(2, store.StatusDone, 0)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: 1001, MergeSHA: mergeA},
			{Repository: "sperano/gordon", Number: 67, TaskID: 1001, MergeSHA: mergeB},
			{Repository: "sperano/gordon", Number: 68, TaskID: 1001},
			{Repository: "sperano/gordon", Number: 70, TaskID: 1002, MergeSHA: otherMerge}}}
}

func taskBuildsResolver(s graph.Store, f graph.Fonderie) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Fonderie: f}
}

func upFonderie(snap *fonderie.Snapshot) *fakeFonderie {
	return &fakeFonderie{state: fonderie.State{Status: fonderie.Up, Snapshot: snap}}
}

// TestTaskBuildsOfItsMerges: a task's builds are the snapshot's builds of
// its merge commits, by SHA or absorbed by another head's build, in every
// queue, in the snapshot's order; its pull requests carry their merge
// commit.
func TestTaskBuildsOfItsMerges(t *testing.T) {
	r := taskBuildsResolver(mergesStore(), upFonderie(mergesSnapshot()))
	wantData(t, runResolver(t, r, `{ task(id: 1) { pullRequests { number mergeSha } builds { id image sha } } }`),
		`{"task":{"pullRequests":[{"number":68,"mergeSha":null},{"number":67,"mergeSha":"`+mergeB+`"},
		{"number":66,"mergeSha":"`+mergeA+`"}],"builds":[
		{"id":"push-aaaaaaaaaaaa-111111","image":"gordon","sha":"`+mergeA+`"},
		{"id":"push-dddddddddddd-111111","image":"gordon","sha":"`+strings.Repeat("d", 40)+`"},
		{"id":"reconcile-eeeeeeeeeeee-111111","image":"gordon","sha":"`+strings.Repeat("e", 40)+`"},
		{"id":"push-aaaaaaaaaaaa-222222","image":"gordon-web","sha":"`+mergeA+`"}]}}`)
	wantData(t, runResolver(t, r, `{ task(id: 2) { builds { id } } }`),
		`{"task":{"builds":[{"id":"push-cccccccccccc-111111"}]}}`)
}

// TestTaskBuildsEmpty: no builds without fonderie, before its first
// snapshot, for a task with no merged pull request, and for a task
// without a Vikunja task; fonderie off reads no pull request.
func TestTaskBuildsEmpty(t *testing.T) {
	unmerged := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 68, TaskID: 1001}}}
	gordonOnly := &graphtest.Store{Views: []store.TaskView{gordonOnlyView()},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: store.NoVikunjaID, MergeSHA: mergeA}}}
	cases := []struct {
		name string
		s    *graphtest.Store
		f    graph.Fonderie
		id   int
	}{
		{"fonderie off", mergesStore(), nil, 1},
		{"no snapshot yet", mergesStore(), &fakeFonderie{state: fonderie.State{Status: fonderie.Connecting}}, 1},
		{"no merged pull request", unmerged, upFonderie(mergesSnapshot()), 1},
		{"no Vikunja task", gordonOnly, upFonderie(mergesSnapshot()), 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := `{ task(id: ` + strconv.Itoa(c.id) + `) { builds { id } } }`
			wantData(t, runResolver(t, taskBuildsResolver(c.s, c.f), q), `{"task":{"builds":[]}}`)
		})
	}
	s := mergesStore()
	runResolver(t, taskBuildsResolver(s, nil), `{ task(id: 1) { builds { id } } }`)
	if n := s.Reads["TaskPullRequests"]; n != 0 {
		t.Errorf("fonderie off: TaskPullRequests read %d times, want 0", n)
	}
}

// TestTaskBuildsStoreFailure: a failed pull request read is the field's
// error.
func TestTaskBuildsStoreFailure(t *testing.T) {
	s := mergesStore()
	s.Fail = map[string]error{"TaskPullRequests": errors.New("connection refused")}
	wantError(t, runResolver(t, taskBuildsResolver(s, upFonderie(mergesSnapshot())), `{ task(id: 1) { builds { id } } }`),
		"connection refused", `{"task":null}`)
}
