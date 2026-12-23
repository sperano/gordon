package graph_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// awaiting is view, an agent's subtask awaiting the owner's go.
func awaiting(id int64, status store.TaskStatus, minutes int) store.TaskView {
	v := view(id, status, minutes)
	v.AwaitingApproval = true
	return v
}

func TestBoardHasALaneOfTasksNeedingApproval(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 0), awaiting(2, store.StatusBacklog, 3),
		awaiting(3, store.StatusQueued, 5), view(4, store.StatusBacklog, 1), awaiting(5, store.StatusBacklog, 1)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1}}}
	wantData(t, run(t, s, `{ board(project: "gordon") {
		columns { status total tasks { id awaitingApproval } }
		needsApproval { total tasks { id status awaitingApproval } }
		parents { task parent { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","total":1,"tasks":[{"id":"4","awaitingApproval":false}]},
		{"status":"QUEUED","total":0,"tasks":[]},{"status":"RUNNING","total":0,"tasks":[]},
		{"status":"WAITING_ON_YOU","total":1,"tasks":[{"id":"1","awaitingApproval":false}]},
		{"status":"REVIEW","total":0,"tasks":[]},{"status":"READY_TO_MERGE","total":0,"tasks":[]},
		{"status":"DONE","total":0,"tasks":[]},{"status":"WONT_DO","total":0,"tasks":[]}],
		"needsApproval":{"total":3,"tasks":[{"id":"3","status":"QUEUED","awaitingApproval":true},
		{"id":"2","status":"BACKLOG","awaitingApproval":true},{"id":"5","status":"BACKLOG","awaitingApproval":true}]},
		"parents":[{"task":"2","parent":{"id":"1"}}]}}`)
}

func TestBoardWithoutTasksNeedingApprovalHasAnEmptyLane(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ board { needsApproval { total tasks { id } } } }`),
		`{"board":{"needsApproval":{"total":0,"tasks":[]}}}`)
}

func TestBoardLaneNeedingApprovalHoldsTheMostRecent(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.BoardColumnLimit {
		s.Views = append(s.Views, awaiting(int64(i+1), store.StatusBacklog, 2*i))
	}
	s.Views = append(s.Views, awaiting(graph.BoardColumnLimit+1, store.StatusQueued, 1))
	var got struct {
		Board struct {
			NeedsApproval struct {
				Total int
				Tasks []struct{ ID string }
			}
		}
	}
	a := run(t, s, `{ board { needsApproval { total tasks { id } } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	lane := got.Board.NeedsApproval
	last := len(lane.Tasks) - 1
	if lane.Total != graph.BoardColumnLimit+1 || len(lane.Tasks) != graph.BoardColumnLimit ||
		lane.Tasks[0].ID != "200" || lane.Tasks[last-1].ID != "2" || lane.Tasks[last].ID != "201" {
		t.Fatalf("lane total %d, %d tasks %v; want total 201, 200 tasks from 200 down to 2, then 201 (queued, minute 1)",
			lane.Total, len(lane.Tasks), lane.Tasks)
	}
}

const boardPullRequestsQuery = `{ board { pullRequests { task pullRequests { repository number url } } } }`

func TestBoardLinksItsTasksPullRequestsByTaskID(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(4, store.StatusBacklog, 4), awaiting(5, store.StatusBacklog, 5),
		view(3, store.StatusDone, 3), view(1, store.StatusReview, 1)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 4}, {Repository: "sperano/gordon", Number: 66, TaskID: 4},
			{Repository: "sperano/vigie", Number: 3, TaskID: 5}, {Repository: "sperano/gordon", Number: 70, TaskID: 3},
			{Repository: "sperano/gordon", Number: 90, TaskID: 9}}}
	// By task id, not in the board's order (the lane's 5, then backlog's
	// 4, then done's 3); task 1 has none, so no entry; task 9 is not on
	// the board.
	wantData(t, run(t, s, boardPullRequestsQuery), `{"board":{"pullRequests":[
		{"task":"3","pullRequests":[{"repository":"sperano/gordon","number":70,"url":"https://github.com/sperano/gordon/pull/70"}]},
		{"task":"4","pullRequests":[{"repository":"sperano/gordon","number":66,"url":"https://github.com/sperano/gordon/pull/66"},
		{"repository":"sperano/gordon","number":60,"url":"https://github.com/sperano/gordon/pull/60"}]},
		{"task":"5","pullRequests":[{"repository":"sperano/vigie","number":3,"url":"https://github.com/sperano/vigie/pull/3"}]}]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 1 {
		t.Errorf("PullRequestsOf read %d times, want once for every task", n)
	}
}

func TestEmptyBoardReadsNoPullRequest(t *testing.T) {
	s := &graphtest.Store{PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1}}}
	wantData(t, run(t, s, boardPullRequestsQuery), `{"board":{"pullRequests":[]}}`)
	if n := s.Reads["PullRequestsOf"]; n != 0 {
		t.Errorf("PullRequestsOf read %d times, want none", n)
	}
}

func TestBoardPullRequestsFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 1)},
		Fail: map[string]error{"PullRequestsOf": errors.New("connection refused")}}
	wantError(t, run(t, s, boardPullRequestsQuery), "connection refused", `null`)
}

func TestBoardReadsNoPullRequestUnlessSelected(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 1)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 60, TaskID: 1}}}
	wantData(t, run(t, s, `{ board { project } }`), `{"board":{"project":null}}`)
	if n := s.Reads["PullRequestsOf"]; n != 0 {
		t.Errorf("PullRequestsOf read %d times, want none", n)
	}
}
