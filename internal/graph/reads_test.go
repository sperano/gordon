package graph_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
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

const boardQueueBlockersQuery = `{ board { queueBlockers { task blocker { id } } } }`

// TestBoardQueueBlockersNamesTheLowestIDOpenBlockerOfEachBlockedTask:
// task 2 (Queued, so in the blocked lane) is blocked by 1 (open: its
// lowest id) and 4 (done, so not its blocker); task 3 (Queued) blocks on
// nothing open, so it has no entry; task 5 (Backlog, kept in its
// column) has its entry, as does task 7 (Waiting on you); task 6 is
// Running with an open blocker: its column, not its relations, leaves
// it out; task 8 (Backlog, no open blocker) has no entry.
func TestBoardQueueBlockersNamesTheLowestIDOpenBlockerOfEachBlockedTask(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 1), blockedView(2, store.StatusQueued, 2),
		view(3, store.StatusQueued, 3), view(4, store.StatusDone, 4), blockedView(5, store.StatusBacklog, 5),
		blockedView(6, store.StatusRunning, 6), blockedView(7, store.StatusWaitingOnYou, 7), view(8, store.StatusBacklog, 8)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationBlockedBy, Other: 4},
			{Task: 2, Kind: store.RelationBlockedBy, Other: 1}, {Task: 5, Kind: store.RelationBlockedBy, Other: 1},
			{Task: 6, Kind: store.RelationBlockedBy, Other: 1}, {Task: 7, Kind: store.RelationBlockedBy, Other: 1}}}
	wantData(t, run(t, s, boardQueueBlockersQuery),
		`{"board":{"queueBlockers":[{"task":"2","blocker":{"id":"1"}},{"task":"5","blocker":{"id":"1"}},
		{"task":"7","blocker":{"id":"1"}}]}}`)
	if n := s.Reads["FirstOpenBlockers"]; n != 1 {
		t.Errorf("FirstOpenBlockers read %d times, want once for every Queued and blocked task", n)
	}
}

func TestEmptyBoardReadsNoQueueBlocker(t *testing.T) {
	s := &graphtest.Store{}
	wantData(t, run(t, s, boardQueueBlockersQuery), `{"board":{"queueBlockers":[]}}`)
	if n := s.Reads["FirstOpenBlockers"]; n != 0 {
		t.Errorf("FirstOpenBlockers read %d times, want none", n)
	}
}

func TestBoardReadsNoQueueBlockerUnlessSelected(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusQueued, 1)},
		Relations: []store.TaskRelation{{Task: 1, Kind: store.RelationBlockedBy, Other: 2}}}
	wantData(t, run(t, s, `{ board { project } }`), `{"board":{"project":null}}`)
	if n := s.Reads["FirstOpenBlockers"]; n != 0 {
		t.Errorf("FirstOpenBlockers read %d times, want none", n)
	}
}

func TestBoardQueueBlockersFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusQueued, 1)},
		Fail: map[string]error{"FirstOpenBlockers": errors.New("connection refused")}}
	wantError(t, run(t, s, boardQueueBlockersQuery), "connection refused", `null`)
}

const boardPlanningQuery = `{ board { planning { task planning { state } } } }`

// TestBoardPlanningNamesEveryBacklogAndWaitingOnYouTaskPlanned: task 3 is
// Running and planned too (a request made before it started), but its
// column is not asked: the badge is never shown as a running pod.
func TestBoardPlanningNamesEveryBacklogAndWaitingOnYouTaskPlanned(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 1), view(2, store.StatusWaitingOnYou, 2),
		view(3, store.StatusRunning, 3), view(4, store.StatusBacklog, 4)}}
	s.Plans = map[int64]store.TaskPlan{
		1: {Planning: &store.PlanningRecord{State: route.PlanningActive, RequestedAt: planAt, UpdatedAt: planAt}},
		2: {Planning: &store.PlanningRecord{State: route.PlanningReady, RequestedAt: planAt, UpdatedAt: planAt}},
		3: {Planning: &store.PlanningRecord{State: route.PlanningActive, RequestedAt: planAt, UpdatedAt: planAt}},
	}
	wantData(t, run(t, s, boardPlanningQuery), `{"board":{"planning":[
		{"task":"1","planning":{"state":"PLANNING"}},{"task":"2","planning":{"state":"PLAN_READY"}}]}}`)
	if n := s.Reads["PlanningOf"]; n != 1 {
		t.Errorf("PlanningOf read %d times, want once for every Backlog and Waiting on you task", n)
	}
}

func TestEmptyBoardReadsNoPlanning(t *testing.T) {
	s := &graphtest.Store{}
	wantData(t, run(t, s, boardPlanningQuery), `{"board":{"planning":[]}}`)
	if n := s.Reads["PlanningOf"]; n != 0 {
		t.Errorf("PlanningOf read %d times, want none", n)
	}
}

func TestBoardReadsNoPlanningUnlessSelected(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 1)}}
	s.Plans = map[int64]store.TaskPlan{1: {Planning: &store.PlanningRecord{State: route.PlanningActive, RequestedAt: planAt, UpdatedAt: planAt}}}
	wantData(t, run(t, s, `{ board { project } }`), `{"board":{"project":null}}`)
	if n := s.Reads["PlanningOf"]; n != 0 {
		t.Errorf("PlanningOf read %d times, want none", n)
	}
}

func TestBoardPlanningFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 1)},
		Fail: map[string]error{"PlanningOf": errors.New("connection refused")}}
	wantError(t, run(t, s, boardPlanningQuery), "connection refused", `null`)
}

// TestBoardTaskCoresAndMemoryAreOverridesNullWithoutOne: the board's
// cards read a task's own cores and memory choice, like the task page's,
// to resolve against the project's defaults (newTaskOptions) themselves.
func TestBoardTaskCoresAndMemoryAreOverridesNullWithoutOne(t *testing.T) {
	withChoice := view(1, store.StatusBacklog, 1)
	withChoice.Row.Cores, withChoice.Row.Memory = "big", "8gi"
	s := &graphtest.Store{Views: []store.TaskView{withChoice, view(2, store.StatusBacklog, 2)}}
	// Most recently changed first: task 2 (minute 2) before task 1 (minute 1).
	wantData(t, run(t, s, `{ board { columns { tasks { id cores memory } } } }`), `{"board":{"columns":[
		{"tasks":[{"id":"2","cores":null,"memory":null},{"id":"1","cores":"big","memory":"8gi"}]},
		{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]}]}}`)
}
