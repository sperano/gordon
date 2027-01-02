package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// planningBoardQuery is the board's read (graph's board) with its
// planning lane: boardQuery and SplitPlanning.
var planningBoardQuery = func() store.TaskQuery {
	q := boardQuery
	q.SplitPlanning = true
	return q
}()

// planningLaneTasks sets tasks 101 to 110 up for the planning lane
// tests, each changed at its id's minute, with their latest planning
// request:
//
//	101 backlog         planning
//	102 waiting on you  waiting
//	103 backlog         needs_answer
//	104 waiting on you  plan_ready, its plan awaiting approval
//	105 backlog         failed
//	106 backlog         superseded
//	107 backlog         planning, blocked by 110
//	108 backlog         planning, a proposed subtask
//	109 running         planning
//	110 backlog         none
func planningLaneTasks(t *testing.T) (*store.Store, string) {
	t.Helper()
	owner, web, dbURL := webStore(t)
	rows := []store.TaskRow{taskRow(107, store.StatusBacklog), taskRow(108, store.StatusBacklog),
		taskRow(109, store.StatusBacklog), taskRow(110, store.StatusBacklog)}
	rels := []store.TaskRelation{{Task: 107, Kind: store.RelationBlockedBy, Other: 110}}
	if _, err := owner.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	statuses := map[int64]store.TaskStatus{102: store.StatusWaitingOnYou, 104: store.StatusWaitingOnYou,
		109: store.StatusRunning}
	for id := int64(101); id <= 110; id++ {
		status, ok := statuses[id]
		if !ok {
			status = store.StatusBacklog
		}
		setTask(t, dbURL, id, status, "gordon", int(id-100))
	}
	states := map[int64]string{101: "planning", 102: "waiting", 103: "needs_answer", 104: "plan_ready",
		105: "failed", 106: "superseded", 107: "planning", 108: "planning", 109: "planning"}
	for id, state := range states {
		planningState(t, dbURL, id, state)
	}
	unapprovedPlan(t, dbURL, 104, false)
	proposeSubtasks(t, dbURL, []proposal{{108, "proposed"}})
	return web, dbURL
}

// TestWebTasksSplitPlanning: the Backlog and Waiting on you tasks whose
// request waits for its Session or is being planned are in the planning
// lane and no status lane, a blocked one included; an answered, failed
// or superseded request leaves its task in its status's lane (or the
// approval lane, its plan ready), a proposed subtask stays in the
// approval lane, and a Running task keeps its lane.
func TestWebTasksSplitPlanning(t *testing.T) {
	web, _ := planningLaneTasks(t)
	views, totals, err := web.Tasks(ctx, planningBoardQuery)
	if err != nil {
		t.Fatal(err)
	}
	backlog, running := store.TaskLane{Status: store.StatusBacklog}, store.TaskLane{Status: store.StatusRunning}
	want := map[store.TaskLane][]int64{store.PlanningLane: {101, 102, 107}, store.ApprovalLane: {104, 108},
		backlog: {103, 105, 106, 110}, running: {109}}
	if got := laneIDs(planningBoardQuery, views); !reflect.DeepEqual(got, want) {
		t.Errorf("lanes = %v, want %v", got, want)
	}
	wantTotals := map[store.TaskLane]int{store.PlanningLane: 3, store.ApprovalLane: 2, backlog: 4, running: 1}
	if !reflect.DeepEqual(totals, wantTotals) {
		t.Errorf("totals = %v, want %v", totals, wantTotals)
	}
}

// TestWebTasksWithoutSplitPlanning: without it, a task being planned
// stays in its status's lane, a blocked Backlog one (107) included: the
// blocked lane holds only Queued tasks.
func TestWebTasksWithoutSplitPlanning(t *testing.T) {
	web, _ := planningLaneTasks(t)
	views, totals, err := web.Tasks(ctx, boardQuery)
	if err != nil {
		t.Fatal(err)
	}
	backlog, waiting := store.TaskLane{Status: store.StatusBacklog}, store.TaskLane{Status: store.StatusWaitingOnYou}
	lanes := laneIDs(boardQuery, views)
	if got := lanes[backlog]; !reflect.DeepEqual(got, []int64{101, 103, 105, 106, 107, 110}) || totals[backlog] != 6 {
		t.Errorf("backlog = %v (total %d), want [101 103 105 106 107 110] (total 6)", got, totals[backlog])
	}
	if got := lanes[waiting]; !reflect.DeepEqual(got, []int64{102}) || totals[waiting] != 1 {
		t.Errorf("waiting on you = %v (total %d), want [102] (total 1)", got, totals[waiting])
	}
	if got := lanes[store.BlockedLane]; got != nil || totals[store.BlockedLane] != 0 {
		t.Errorf("blocked lane = %v (total %d), want none", got, totals[store.BlockedLane])
	}
	if _, ok := totals[store.PlanningLane]; ok {
		t.Errorf("totals = %v, want no planning lane", totals)
	}
}

// TestWebTasksPlanningLaneLimit: the planning lane's limit takes its
// most recently changed tasks, whatever their status, and counts them
// all.
func TestWebTasksPlanningLaneLimit(t *testing.T) {
	web, _ := planningLaneTasks(t)
	q := planningBoardQuery
	q.Limit = 2
	views, totals, err := web.Tasks(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if got := laneIDs(q, views)[store.PlanningLane]; !reflect.DeepEqual(got, []int64{102, 107}) ||
		totals[store.PlanningLane] != 3 {
		t.Errorf("planning lane = %v (total %d), want [102 107] (total 3)", got, totals[store.PlanningLane])
	}
}

// TestWebTasksPlanningLaneEndsWithTheRequest: once the Session answers,
// the task is back in its status's lane.
func TestWebTasksPlanningLaneEndsWithTheRequest(t *testing.T) {
	web, dbURL := planningLaneTasks(t)
	storetest.Exec(t, dbURL, `UPDATE task_planning SET state = 'needs_answer' WHERE task_id = 101`)
	views, _, err := web.Tasks(ctx, planningBoardQuery)
	if err != nil {
		t.Fatal(err)
	}
	backlog := store.TaskLane{Status: store.StatusBacklog}
	lanes := laneIDs(planningBoardQuery, views)
	if got := lanes[store.PlanningLane]; !reflect.DeepEqual(got, []int64{102, 107}) {
		t.Errorf("planning lane = %v, want [102 107]", got)
	}
	if got := lanes[backlog]; !reflect.DeepEqual(got, []int64{101, 103, 105, 106, 110}) {
		t.Errorf("backlog = %v, want [101 103 105 106 110]", got)
	}
}

// TestWebTaskViewPlanningPending: TaskView reads whether the task's
// request is under way, for a waiting and a planning request only.
func TestWebTaskViewPlanningPending(t *testing.T) {
	web, _ := planningLaneTasks(t)
	want := map[int64]bool{101: true, 102: true, 103: false, 104: false, 105: false, 106: false, 110: false}
	for id, pending := range want {
		v, err := web.TaskView(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if v.PlanningPending != pending {
			t.Errorf("task %d: PlanningPending = %v, want %v", id, v.PlanningPending, pending)
		}
	}
}
