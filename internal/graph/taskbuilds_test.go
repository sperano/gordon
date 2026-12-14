package graph_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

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

// mergeBuild is a build of commit sha that absorbed the requests merged.
func mergeBuild(id, image, sha string, merged ...string) store.ImageBuild {
	return store.ImageBuild{ID: id, Image: image, Environment: "hollingsworth", Kind: store.BuildBranchHead,
		Ref: "main", Branch: "main", SHA: sha, State: store.BuildSucceeded, RequestedBy: "github:eric",
		Source: store.BuildSourcePush, Attempt: 1, CreatedAt: buildAt, MergedIDs: merged}
}

// mergeBuilds are, oldest first, builds of task 1's merge commits (by
// SHA, or absorbed by a newer head's build) and of other commits.
func mergeBuilds() []store.ImageBuild {
	return []store.ImageBuild{
		mergeBuild("push-aaaaaaaaaaaa-111111", "gordon", mergeA),
		mergeBuild("push-dddddddddddd-111111", "gordon", strings.Repeat("d", 40), "push-bbbbbbbbbbbb-111111"),
		mergeBuild("push-cccccccccccc-111111", "gordon", otherMerge),
		mergeBuild("reconcile-eeeeeeeeeeee-111111", "gordon", strings.Repeat("e", 40), "reconcile-aaaaaaaaaaaa-111111"),
		// A manual request's id, or a head request id of another commit
		// sharing the prefix's first digits, is no match.
		mergeBuild("push-ffffffffffff-111111", "gordon", strings.Repeat("f", 40),
			"manual-aaaaaaaaaaaa-111111", "push-aaaaaaaaaaa-111111", "push-aaaaaaaaaaaab-111111"),
		mergeBuild("push-aaaaaaaaaaaa-222222", "gordon-web", mergeA),
	}
}

// mergesStore holds task 1 with a pull request merged as mergeA, one as
// mergeB and an open one, and task 2 with one merged as otherMerge.
func mergesStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusDone, 0), view(2, store.StatusDone, 0)},
		Builds: mergeBuilds(),
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: 1001, MergeSHA: mergeA},
			{Repository: "sperano/gordon", Number: 67, TaskID: 1001, MergeSHA: mergeB},
			{Repository: "sperano/gordon", Number: 68, TaskID: 1001},
			{Repository: "sperano/gordon", Number: 70, TaskID: 1002, MergeSHA: otherMerge}}}
}

func taskBuildsResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting()}
}

// TestTaskBuildsOfItsMerges: a task's builds are the stored builds of
// its merge commits, by SHA or absorbed by another head's build, in every
// queue, oldest first; its pull requests carry their merge commit.
func TestTaskBuildsOfItsMerges(t *testing.T) {
	s := mergesStore()
	r := taskBuildsResolver(s)
	wantData(t, runResolver(t, r, `{ task(id: 1) { pullRequests { number mergeSha } builds { id image sha } } }`),
		`{"task":{"pullRequests":[{"number":68,"mergeSha":null},{"number":67,"mergeSha":"`+mergeB+`"},
		{"number":66,"mergeSha":"`+mergeA+`"}],"builds":[
		{"id":"push-aaaaaaaaaaaa-111111","image":"gordon","sha":"`+mergeA+`"},
		{"id":"push-dddddddddddd-111111","image":"gordon","sha":"`+strings.Repeat("d", 40)+`"},
		{"id":"reconcile-eeeeeeeeeeee-111111","image":"gordon","sha":"`+strings.Repeat("e", 40)+`"},
		{"id":"push-aaaaaaaaaaaa-222222","image":"gordon-web","sha":"`+mergeA+`"}]}}`)
	wantData(t, runResolver(t, r, `{ task(id: 2) { builds { id } } }`),
		`{"task":{"builds":[{"id":"push-cccccccccccc-111111"}]}}`)
	if n := s.Reads["BuildsOfCommits"]; n != 2 {
		t.Errorf("BuildsOfCommits read %d times, want once per task", n)
	}
}

// TestTaskBuildsEmpty: no builds for a task with no merged pull request
// (the builds then unread) or without a Vikunja task, nor while no build
// is of its merges.
func TestTaskBuildsEmpty(t *testing.T) {
	unmerged := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)}, Builds: mergeBuilds(),
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 68, TaskID: 1001}}}
	gordonOnly := &graphtest.Store{Views: []store.TaskView{gordonOnlyView()}, Builds: mergeBuilds(),
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: store.NoVikunjaID, MergeSHA: mergeA}}}
	unbuilt := mergesStore()
	unbuilt.Builds = nil
	cases := []struct {
		name string
		s    *graphtest.Store
		id   int
	}{
		{"no merged pull request", unmerged, 1},
		{"no Vikunja task", gordonOnly, 3},
		{"no build of its merges", unbuilt, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := `{ task(id: ` + strconv.Itoa(c.id) + `) { builds { id } } }`
			wantData(t, runResolver(t, taskBuildsResolver(c.s), q), `{"task":{"builds":[]}}`)
		})
	}
	if n := unmerged.Reads["BuildsOfCommits"]; n != 0 {
		t.Errorf("no merged pull request: BuildsOfCommits read %d times, want 0", n)
	}
}

// TestTaskBuildsStoreFailure: a failed pull request or build read is the
// field's error.
func TestTaskBuildsStoreFailure(t *testing.T) {
	for _, read := range []string{"TaskPullRequests", "BuildsOfCommits"} {
		t.Run(read, func(t *testing.T) {
			s := mergesStore()
			s.Fail = map[string]error{read: errors.New("connection refused")}
			wantError(t, runResolver(t, taskBuildsResolver(s), `{ task(id: 1) { builds { id } } }`),
				"connection refused", `{"task":null}`)
		})
	}
}
