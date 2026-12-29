package graph_test

import (
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

const readyPullRequestsQuery = `{ inbox { readyToMerge { id }
	readyToMergePullRequests { task pullRequests { repository number url } } } }`

func TestInboxLinksTheReadyTasksPullRequests(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReadyToMerge, 1), view(2, store.StatusReview, 2),
		view(3, store.StatusReadyToMerge, 3), view(4, store.StatusReadyToMerge, 4), view(9, store.StatusReadyToMerge, 9)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1},
			{Repository: "sperano/gordon", Number: 66, TaskID: 1}, {Repository: "sperano/gordon", Number: 70, TaskID: 2},
			{Repository: "sperano/vigie", Number: 3, TaskID: 3}, {Repository: "sperano/gordon", Number: 80, TaskID: 9}}}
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
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1}}}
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
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1}}}
	wantData(t, run(t, s, `{ inbox { readyToMerge { id } } }`), `{"inbox":{"readyToMerge":[{"id":"1"}]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 0 {
		t.Errorf("PullRequestsOf read %d times, want none", n)
	}
}

func TestInboxListsTasksAwaitingApprovalApart(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 0), awaiting(2, store.StatusBacklog, 3),
		awaiting(3, store.StatusWaitingOnYou, 5), awaiting(4, store.StatusQueued, 1), view(5, store.StatusBacklog, 9),
		awaiting(6, store.StatusReview, 2), view(7, store.StatusReview, 4)}}
	// Each awaiting task is in its own section only, whatever its status;
	// backlog 5, not awaiting, is in none.
	wantData(t, run(t, s, `{ inbox { waitingOnYou { id } awaitingApproval { id awaitingApproval } review { id } } }`),
		`{"inbox":{"waitingOnYou":[{"id":"1"}],
		"awaitingApproval":[{"id":"3","awaitingApproval":true},{"id":"2","awaitingApproval":true},
		{"id":"6","awaitingApproval":true},{"id":"4","awaitingApproval":true}],
		"review":[{"id":"7"}]}}`)
	// One read has every section, so they come from one snapshot.
	if n := s.Reads["Tasks"]; n != 1 {
		t.Errorf("Tasks read %d times, want once", n)
	}
}

func TestInboxAwaitingApprovalLeavesOutSnoozedTasks(t *testing.T) {
	later := snoozeNow.Add(time.Hour)
	snoozed, blocked := awaiting(1, store.StatusBacklog, 1), awaiting(2, store.StatusWaitingOnYou, 2)
	snoozed.Snooze.Until = &later
	blocked.OpenBlockers = 1
	s := &graphtest.Store{Now: snoozeNow, Views: []store.TaskView{snoozed, blocked, awaiting(3, store.StatusBacklog, 0)}}
	// 1 is snoozed for an hour; 2 waits on the owner behind an open blocker.
	wantData(t, run(t, s, `{ inbox { awaitingApproval { id } } }`), `{"inbox":{"awaitingApproval":[{"id":"3"}]}}`)
}

func TestEmptyInboxAwaitsNoApproval(t *testing.T) {
	wantData(t, run(t, &graphtest.Store{}, `{ inbox { awaitingApproval { id } } }`), `{"inbox":{"awaitingApproval":[]}}`)
}

// planWaits is a view of a task whose plan waits for the owner's go.
func planWaits(id int64, status store.TaskStatus, minutes int) store.TaskView {
	v := view(id, status, minutes)
	v.PlanAwaitingApproval = true
	return v
}

func TestInboxListsTasksWhosePlanWaitsUnderAwaitingApproval(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 0), planWaits(2, store.StatusBacklog, 4),
		planWaits(3, store.StatusWaitingOnYou, 2), awaiting(4, store.StatusBacklog, 3)}}
	// Plans 2 and 3 and subtask 4 share the section, the most recently
	// changed first; 3 is not also waiting on you.
	wantData(t, run(t, s, `{ inbox { waitingOnYou { id } awaitingApproval { id awaitingApproval planAwaitingApproval } } }`),
		`{"inbox":{"waitingOnYou":[{"id":"1"}],
		"awaitingApproval":[{"id":"2","awaitingApproval":false,"planAwaitingApproval":true},
		{"id":"4","awaitingApproval":true,"planAwaitingApproval":false},
		{"id":"3","awaitingApproval":false,"planAwaitingApproval":true}]}}`)
}

func TestBoardListsTasksWhosePlanWaitsUnderNeedsApproval(t *testing.T) {
	// As in the inbox: a task whose plan waits for the owner's go leaves
	// its status's column for needsApproval, beside an agent's proposal.
	s := &graphtest.Store{Views: []store.TaskView{planWaits(1, store.StatusBacklog, 0), awaiting(2, store.StatusBacklog, 1)}}
	wantData(t, run(t, s, `{ board(project: "gordon") { columns { status total tasks { id } }
		needsApproval { total tasks { id planAwaitingApproval } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","total":0,"tasks":[]},
		{"status":"QUEUED","total":0,"tasks":[]},{"status":"RUNNING","total":0,"tasks":[]},
		{"status":"WAITING_ON_YOU","total":0,"tasks":[]},{"status":"REVIEW","total":0,"tasks":[]},
		{"status":"READY_TO_MERGE","total":0,"tasks":[]},{"status":"DONE","total":0,"tasks":[]},
		{"status":"WONT_DO","total":0,"tasks":[]}],
		"needsApproval":{"total":2,"tasks":[{"id":"2","planAwaitingApproval":false},{"id":"1","planAwaitingApproval":true}]}}}`)
}
