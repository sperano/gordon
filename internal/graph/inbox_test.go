package graph_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

const readyPullRequestsQuery = `{ inbox { readyToMerge { id }
	readyToMergePullRequests { task pullRequests { repository number url } } } }`

func TestInboxLinksTheReadyTasksPullRequests(t *testing.T) {
	gordonOnly := view(9, store.StatusReadyToMerge, 9)
	gordonOnly.Row.VikunjaID = store.NoVikunjaID
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReadyToMerge, 1), view(2, store.StatusReview, 2),
		view(3, store.StatusReadyToMerge, 3), view(4, store.StatusReadyToMerge, 4), gordonOnly},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1001},
			{Repository: "sperano/gordon", Number: 66, TaskID: 1001}, {Repository: "sperano/gordon", Number: 70, TaskID: 1002},
			{Repository: "sperano/vigie", Number: 3, TaskID: 1003}, {Repository: "sperano/gordon", Number: 80, TaskID: 9}}}
	wantData(t, run(t, s, readyPullRequestsQuery), `{"inbox":{"readyToMerge":[{"id":"9"},{"id":"4"},{"id":"3"},{"id":"1"}],
		"readyToMergePullRequests":[
		{"task":"9","pullRequests":[{"repository":"sperano/gordon","number":80,"url":"https://github.com/sperano/gordon/pull/80"}]},
		{"task":"3","pullRequests":[{"repository":"sperano/vigie","number":3,"url":"https://github.com/sperano/vigie/pull/3"}]},
		{"task":"1","pullRequests":[{"repository":"sperano/gordon","number":66,"url":"https://github.com/sperano/gordon/pull/66"},
		{"repository":"sperano/gordon","number":60,"url":"https://github.com/sperano/gordon/pull/60"}]}]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 1 {
		t.Errorf("PullRequestsOf read %d times, want once for every ready task", n)
	}
}

func TestInboxWithoutReadyTasksReadsNoPullRequest(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 1)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1001}}}
	wantData(t, run(t, s, readyPullRequestsQuery), `{"inbox":{"readyToMerge":[],"readyToMergePullRequests":[]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 0 {
		t.Errorf("PullRequestsOf read %d times, want none", n)
	}
}

func TestInboxReadyPullRequestsFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReadyToMerge, 1)},
		Fail: map[string]error{"PullRequestsOf": errors.New("connection refused")}}
	wantError(t, run(t, s, readyPullRequestsQuery), "connection refused", `null`)
}

func TestInboxReadsNoPullRequestUnlessSelected(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReadyToMerge, 1)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1001}}}
	wantData(t, run(t, s, `{ inbox { readyToMerge { id } } }`), `{"inbox":{"readyToMerge":[{"id":"1"}]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 0 {
		t.Errorf("PullRequestsOf read %d times, want none", n)
	}
}
