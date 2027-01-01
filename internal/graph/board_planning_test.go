package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planningView is view with its planning request under way, as the
// store reads it (TaskView.PlanningPending).
func planningView(id int64, status store.TaskStatus, minutes int) store.TaskView {
	v := view(id, status, minutes)
	v.PlanningPending = true
	return v
}

// planningLaneStore holds one task of each case the planning lane tells
// apart: 1 in the backlog and 2 waiting on the owner, both being
// planned, 3 being planned and blocked (planning wins), 4 a proposal
// being planned (approval wins), 5 in the backlog with no request under
// way, 6 Queued with one (no status a request is ever under way in: it
// keeps its column).
func planningLaneStore() *graphtest.Store {
	blocked := planningView(3, store.StatusBacklog, 3)
	blocked.OpenBlockers = 1
	proposal := awaiting(4, store.StatusBacklog, 4)
	proposal.PlanningPending = true
	return &graphtest.Store{Views: []store.TaskView{planningView(1, store.StatusBacklog, 1),
		planningView(2, store.StatusWaitingOnYou, 2), blocked, proposal, view(5, store.StatusBacklog, 5),
		planningView(6, store.StatusQueued, 6)}}
}

func TestBoardHasALaneOfTasksBeingPlanned(t *testing.T) {
	wantData(t, run(t, planningLaneStore(), `{ board(project: "gordon") {
		columns { status total tasks { id } }
		needsApproval { total tasks { id } }
		planningLane { total tasks { id status } }
		blocked { total tasks { id } } } }`),
		`{"board":{"columns":[{"status":"BACKLOG","total":1,"tasks":[{"id":"5"}]},
		{"status":"QUEUED","total":1,"tasks":[{"id":"6"}]},{"status":"RUNNING","total":0,"tasks":[]},
		{"status":"WAITING_ON_YOU","total":0,"tasks":[]},{"status":"REVIEW","total":0,"tasks":[]},
		{"status":"READY_TO_MERGE","total":0,"tasks":[]},{"status":"DONE","total":0,"tasks":[]},
		{"status":"WONT_DO","total":0,"tasks":[]}],
		"needsApproval":{"total":1,"tasks":[{"id":"4"}]},
		"planningLane":{"total":3,"tasks":[{"id":"3","status":"BACKLOG"},{"id":"2","status":"WAITING_ON_YOU"},
		{"id":"1","status":"BACKLOG"}]},
		"blocked":{"total":0,"tasks":[]}}}`)
}

func TestBoardWithoutTasksBeingPlannedHasAnEmptyPlanningLane(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ board { planningLane { total tasks { id } } } }`),
		`{"board":{"planningLane":{"total":0,"tasks":[]}}}`)
}

// TestBoardReadsThePlanningLanesBadgesAndPullRequests: a task of the
// planning lane keeps its planning badge (its base revision included)
// and its pull requests.
func TestBoardReadsThePlanningLanesBadgesAndPullRequests(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{planningView(2, store.StatusWaitingOnYou, 2)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 62, TaskID: 2}},
		Plans: map[int64]store.TaskPlan{2: {Planning: &store.PlanningRecord{State: route.PlanningWaiting,
			RequestedAt: planAt, UpdatedAt: planAt, BaseRevision: 3}}}}
	wantData(t, run(t, s, boardPlanningQuery),
		`{"board":{"planning":[{"task":"2","planning":{"state":"WAITING_FOR_SESSION"}}]}}`)
	wantData(t, run(t, s, `{ board { planning { task planning { baseRevision } } } }`),
		`{"board":{"planning":[{"task":"2","planning":{"baseRevision":3}}]}}`)
	wantData(t, run(t, s, boardPullRequestsQuery), `{"board":{"pullRequests":[
		{"task":"2","pullRequests":[{"repository":"sperano/gordon","number":62,"url":"https://github.com/sperano/gordon/pull/62"}]}]}}`)
}
