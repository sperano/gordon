package graph_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// blockedView is view with one open task blocking it, as the store
// counts it (TaskView.OpenBlockers).
func blockedView(id int64, status store.TaskStatus, minutes int) store.TaskView {
	v := view(id, status, minutes)
	v.OpenBlockers = 1
	return v
}

// laneStore holds one task of each case the board's lanes tell apart:
// 1 waiting on the owner, 2 waiting and blocked (only the owner starts
// it: it keeps its column), 3 Queued and blocked, 4 in the backlog
// snoozed until unblocked (kept in its column too), 5 Running and
// blocked (its work under way: it keeps its column), 6 waiting and
// snoozed until snoozeEnd, 7 a blocked proposal and 8 a blocked task
// whose plan waits (approval wins), 9 waiting with a done blocker only,
// 10 Queued and snoozed until unblocked.
func laneStore() *graphtest.Store {
	snoozed := blockedView(4, store.StatusBacklog, 4)
	snoozed.Snooze.ForBlockers = true
	timed := view(6, store.StatusWaitingOnYou, 6)
	end := snoozeNow.Add(time.Hour)
	timed.Snooze.Until = &end
	proposal := awaiting(7, store.StatusBacklog, 7)
	proposal.OpenBlockers = 1
	plan := planWaits(8, store.StatusWaitingOnYou, 8)
	plan.OpenBlockers = 1
	queuedSnoozed := view(10, store.StatusQueued, 10)
	queuedSnoozed.Snooze.ForBlockers = true
	return &graphtest.Store{Now: snoozeNow, Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 1),
		blockedView(2, store.StatusWaitingOnYou, 2), blockedView(3, store.StatusQueued, 3), snoozed,
		blockedView(5, store.StatusRunning, 5), timed, proposal, plan, view(9, store.StatusWaitingOnYou, 9),
		queuedSnoozed}}
}

// TestBoardHasALaneOfBlockedTasks: the blocked lane holds only the Queued
// tasks waiting on another (they start by themselves); a blocked Backlog
// or Waiting on you task stays in its column, as only the owner starts it.
func TestBoardHasALaneOfBlockedTasks(t *testing.T) {
	wantData(t, run(t, laneStore(), `{ board(project: "gordon") {
		columns { status total tasks { id } }
		needsApproval { total tasks { id } }
		blocked { total tasks { id status openBlockers snoozedUntilUnblocked } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","total":1,"tasks":[{"id":"4"}]},{"status":"QUEUED","total":0,"tasks":[]},
		{"status":"RUNNING","total":1,"tasks":[{"id":"5"}]},
		{"status":"WAITING_ON_YOU","total":4,"tasks":[{"id":"9"},{"id":"6"},{"id":"2"},{"id":"1"}]},
		{"status":"REVIEW","total":0,"tasks":[]},{"status":"READY_TO_MERGE","total":0,"tasks":[]},
		{"status":"DONE","total":0,"tasks":[]},{"status":"WONT_DO","total":0,"tasks":[]}],
		"needsApproval":{"total":2,"tasks":[{"id":"8"},{"id":"7"}]},
		"blocked":{"total":2,"tasks":[{"id":"10","status":"QUEUED","openBlockers":0,"snoozedUntilUnblocked":true},
		{"id":"3","status":"QUEUED","openBlockers":1,"snoozedUntilUnblocked":false}]}}}`)
}

// TestBoardWaitingOnYouIsTheInboxsButTheTimedSnoozes: the board's
// Waiting on you column holds the inbox's Waiting on you section and the
// tasks snoozed until a time, which the inbox leaves out.
func TestBoardWaitingOnYouIsTheInboxsButTheTimedSnoozes(t *testing.T) {
	a := runResolver(t, snoozeResolver(laneStore()), `{ inbox { waitingOnYou { id } }
		board { columns { status tasks { id snoozedUntil } } } }`)
	var got struct {
		Inbox struct{ WaitingOnYou []struct{ ID string } }
		Board struct {
			Columns []struct {
				Status string
				Tasks  []struct {
					ID           string
					SnoozedUntil *string
				}
			}
		}
	}
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	var inbox, board []string
	for _, task := range got.Inbox.WaitingOnYou {
		inbox = append(inbox, task.ID)
	}
	for _, c := range got.Board.Columns {
		for _, task := range c.Tasks {
			if c.Status == "WAITING_ON_YOU" && task.SnoozedUntil == nil {
				board = append(board, task.ID)
			}
		}
	}
	// Task 2, blocked, is in the board's column; the inbox leaves it out
	// while its blocker is open (store.TaskQuery.Actionable).
	if want := []string{"9", "1"}; !slices.Equal(inbox, want) {
		t.Fatalf("inbox waiting on you %v, want %v", inbox, want)
	}
	if want := []string{"9", "2", "1"}; !slices.Equal(board, want) {
		t.Fatalf("board's waiting on you without a timed snooze %v, want %v", board, want)
	}
}

func TestBoardWithoutBlockedTasksHasAnEmptyLane(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusQueued, 0)}}
	wantData(t, run(t, s, `{ board { blocked { total tasks { id } } columns { status total } } }`),
		`{"board":{"blocked":{"total":0,"tasks":[]},"columns":[{"status":"BACKLOG","total":0},
		{"status":"QUEUED","total":1},{"status":"RUNNING","total":0},{"status":"WAITING_ON_YOU","total":0},
		{"status":"REVIEW","total":0},{"status":"READY_TO_MERGE","total":0},{"status":"DONE","total":0},
		{"status":"WONT_DO","total":0}]}}`)
}

func TestBoardBlockedLaneHoldsTheMostRecent(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.BoardColumnLimit {
		s.Views = append(s.Views, blockedView(int64(i+1), store.StatusQueued, 2*i))
	}
	s.Views = append(s.Views, blockedView(graph.BoardColumnLimit+1, store.StatusQueued, 1))
	var got struct {
		Board struct {
			Blocked struct {
				Total int
				Tasks []struct{ ID string }
			}
		}
	}
	a := run(t, s, `{ board { blocked { total tasks { id } } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	lane := got.Board.Blocked
	last := len(lane.Tasks) - 1
	if lane.Total != graph.BoardColumnLimit+1 || len(lane.Tasks) != graph.BoardColumnLimit ||
		lane.Tasks[0].ID != "200" || lane.Tasks[last-1].ID != "2" || lane.Tasks[last].ID != "201" {
		t.Fatalf("lane total %d, %d tasks %v; want total 201, 200 tasks from 200 down to 2, then 201 (queued, minute 1)",
			lane.Total, len(lane.Tasks), lane.Tasks)
	}
}

func TestBoardLinksTheBlockedLanesPullRequests(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{blockedView(2, store.StatusWaitingOnYou, 2)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 61, TaskID: 2}}}
	wantData(t, run(t, s, boardPullRequestsQuery), `{"board":{"pullRequests":[
		{"task":"2","pullRequests":[{"repository":"sperano/gordon","number":61,"url":"https://github.com/sperano/gordon/pull/61"}]}]}}`)
}

// TestBoardPlanningNamesTheLanesBacklogAndWaitingOnYouTasks: the plan
// waiting on task 1 moved it to needsApproval and task 2's blocker to
// blocked, but they keep their badge; task 3 is Queued, a status no
// planning badge is read for, in either lane or column.
func TestBoardPlanningNamesTheLanesBacklogAndWaitingOnYouTasks(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{planWaits(1, store.StatusWaitingOnYou, 1),
		blockedView(2, store.StatusBacklog, 2), blockedView(3, store.StatusQueued, 3)}}
	s.Plans = map[int64]store.TaskPlan{
		1: {Planning: &store.PlanningRecord{State: route.PlanningReady, RequestedAt: planAt, UpdatedAt: planAt}},
		2: {Planning: &store.PlanningRecord{State: route.PlanningActive, RequestedAt: planAt, UpdatedAt: planAt}},
		3: {Planning: &store.PlanningRecord{State: route.PlanningActive, RequestedAt: planAt, UpdatedAt: planAt}},
	}
	wantData(t, run(t, s, boardPlanningQuery), `{"board":{"planning":[
		{"task":"1","planning":{"state":"PLAN_READY"}},{"task":"2","planning":{"state":"PLANNING"}}]}}`)
}

// TestBoardLeavesAPlanKeptForLaterInItsColumn: a plan the owner kept for
// later stays in the Backlog (badged Plan kept), not in needsApproval.
func TestBoardLeavesAPlanKeptForLaterInItsColumn(t *testing.T) {
	kept := planWaits(1, store.StatusBacklog, 1)
	kept.PlanKept = true
	s := &graphtest.Store{Views: []store.TaskView{kept, planWaits(2, store.StatusBacklog, 2)}}
	wantData(t, run(t, s, `{ board(project: "gordon") { columns { status tasks { id } } needsApproval { tasks { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","tasks":[{"id":"1"}]},{"status":"QUEUED","tasks":[]},
		{"status":"RUNNING","tasks":[]},{"status":"WAITING_ON_YOU","tasks":[]},{"status":"REVIEW","tasks":[]},
		{"status":"READY_TO_MERGE","tasks":[]},{"status":"DONE","tasks":[]},{"status":"WONT_DO","tasks":[]}],
		"needsApproval":{"tasks":[{"id":"2"}]}}}`)
}
