package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// boardQuery is the board's read (graph's board): every status, the
// approval lane with the unapproved plans, and the blocked lane.
var boardQuery = store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog, store.StatusQueued,
	store.StatusRunning, store.StatusWaitingOnYou, store.StatusReview, store.StatusReadyToMerge, store.StatusDone,
	store.StatusWontDo}, Limit: 10, SplitApproval: true, PlanApproval: true, SplitBlocked: true}

// blockedLaneTasks sets tasks 101 to 110 up for the blocked lane tests,
// each changed at its id's minute: 102 (backlog) blocks 101 (waiting on
// the owner), 103 (queued), 105 (running), 107 (backlog, snoozed until
// unblocked), 108 (backlog, a proposed subtask) and 110 (waiting on the
// owner, its plan awaiting approval); 109 (done) blocks 104 (backlog);
// 106 waits on the owner, snoozed until farFuture.
func blockedLaneTasks(t *testing.T) (*store.Store, string) {
	t.Helper()
	owner, web, dbURL := webStore(t)
	var rels []store.TaskRelation
	for _, id := range []int64{101, 103, 105, 107, 108, 110} {
		rels = append(rels, store.TaskRelation{Task: id, Kind: store.RelationBlockedBy, Other: 102})
	}
	rels = append(rels, store.TaskRelation{Task: 104, Kind: store.RelationBlockedBy, Other: 109})
	rows := []store.TaskRow{taskRow(107, store.StatusBacklog), taskRow(108, store.StatusBacklog),
		taskRow(109, store.StatusBacklog), taskRow(110, store.StatusBacklog)}
	if _, err := owner.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	statuses := map[int64]store.TaskStatus{101: store.StatusWaitingOnYou, 102: store.StatusBacklog,
		103: store.StatusQueued, 104: store.StatusBacklog, 105: store.StatusRunning, 106: store.StatusWaitingOnYou,
		107: store.StatusBacklog, 108: store.StatusBacklog, 109: store.StatusDone, 110: store.StatusWaitingOnYou}
	for id, status := range statuses {
		setTask(t, dbURL, id, status, "gordon", int(id-100))
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_for_blockers = true WHERE id = 107`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_until = $1 WHERE id = 106`, farFuture)
	proposeSubtasks(t, dbURL, []proposal{{108, "proposed"}})
	unapprovedPlan(t, dbURL, 110, false)
	return web, dbURL
}

// TestWebTasksSplitBlocked: the Queued tasks an open task blocks are in
// the blocked lane and no status lane; a blocked Backlog (snoozed until
// unblocked or not) or Waiting on you one keeps its lane, as only the
// owner starts it, a Running one keeps its lane too, a done blocker
// blocks nothing, a timed snooze is no blocker, and the approval lane
// wins over the blocked one.
func TestWebTasksSplitBlocked(t *testing.T) {
	web, _ := blockedLaneTasks(t)
	views, totals, err := web.Tasks(ctx, boardQuery)
	if err != nil {
		t.Fatal(err)
	}
	backlog, running := store.TaskLane{Status: store.StatusBacklog}, store.TaskLane{Status: store.StatusRunning}
	waiting, done := store.TaskLane{Status: store.StatusWaitingOnYou}, store.TaskLane{Status: store.StatusDone}
	want := map[store.TaskLane][]int64{store.BlockedLane: {103}, store.ApprovalLane: {108, 110},
		backlog: {102, 104, 107}, running: {105}, waiting: {101, 106}, done: {109}}
	if got := laneIDs(boardQuery, views); !reflect.DeepEqual(got, want) {
		t.Errorf("lanes = %v, want %v", got, want)
	}
	wantTotals := map[store.TaskLane]int{store.BlockedLane: 1, store.ApprovalLane: 2, backlog: 3, running: 1,
		waiting: 2, done: 1}
	if !reflect.DeepEqual(totals, wantTotals) {
		t.Errorf("totals = %v, want %v", totals, wantTotals)
	}
}

// TestWebTasksWithoutSplitBlocked: without it, a blocked task stays in
// its status's lane.
func TestWebTasksWithoutSplitBlocked(t *testing.T) {
	web, _ := blockedLaneTasks(t)
	q := boardQuery
	q.SplitBlocked = false
	views, totals, err := web.Tasks(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	waiting := store.TaskLane{Status: store.StatusWaitingOnYou}
	if got := laneIDs(q, views)[waiting]; !reflect.DeepEqual(got, []int64{101, 106}) || totals[waiting] != 2 {
		t.Errorf("waiting on you = %v (total %d), want [101 106] (total 2)", got, totals[waiting])
	}
	if _, ok := totals[store.BlockedLane]; ok {
		t.Errorf("totals = %v, want no blocked lane", totals)
	}
}

// TestWebTasksBlockedLaneLimit: the blocked lane's limit takes its most
// recently changed tasks and counts them all: 101 and 107 are queued
// too here, 107 snoozed until unblocked.
func TestWebTasksBlockedLaneLimit(t *testing.T) {
	web, dbURL := blockedLaneTasks(t)
	setTask(t, dbURL, 101, store.StatusQueued, "gordon", 1)
	setTask(t, dbURL, 107, store.StatusQueued, "gordon", 7)
	q := boardQuery
	q.Limit = 2
	views, totals, err := web.Tasks(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if got := laneIDs(q, views)[store.BlockedLane]; !reflect.DeepEqual(got, []int64{103, 107}) ||
		totals[store.BlockedLane] != 3 {
		t.Errorf("blocked lane = %v (total %d), want [103 107] (total 3)", got, totals[store.BlockedLane])
	}
}

// TestWebTasksBlockedLaneEndsWithTheBlocker: once the blocker is done,
// or won't be done, its tasks are back in their status lanes, the snooze
// until unblocked ended by its trigger (107, queued here).
func TestWebTasksBlockedLaneEndsWithTheBlocker(t *testing.T) {
	for _, settled := range []store.TaskStatus{store.StatusDone, store.StatusWontDo} {
		t.Run(string(settled), func(t *testing.T) {
			web, dbURL := blockedLaneTasks(t)
			setTask(t, dbURL, 107, store.StatusQueued, "gordon", 7)
			setStatus(t, dbURL, 102, settled)
			views, totals, err := web.Tasks(ctx, boardQuery)
			if err != nil {
				t.Fatal(err)
			}
			if got := laneIDs(boardQuery, views)[store.BlockedLane]; got != nil || totals[store.BlockedLane] != 0 {
				t.Errorf("blocked lane = %v (total %d), want none", got, totals[store.BlockedLane])
			}
			queued := store.TaskLane{Status: store.StatusQueued}
			if got := laneIDs(boardQuery, views)[queued]; !reflect.DeepEqual(got, []int64{103, 107}) {
				t.Errorf("queued = %v, want [103 107]", got)
			}
		})
	}
}

// TestWebTasksLeaveKeptPlans: with LeaveKeptPlans, a plan kept for later
// stays in its status's lane (the board's Backlog) and is read as kept;
// one with a later revision proposed since waits for approval again.
// Without it (the inbox's read), the kept plan waits for approval too.
func TestWebTasksLeaveKeptPlans(t *testing.T) {
	_, web, dbURL := webStore(t)
	unapprovedPlan(t, dbURL, 101, false)
	unapprovedPlan(t, dbURL, 102, false)
	storetest.Exec(t, dbURL, `UPDATE task_plans SET kept_revision = 1, kept_by = 'k', kept_at = now() WHERE task_id IN (101, 102)`)
	storetest.Exec(t, dbURL, `INSERT INTO plan_revisions (task_id, revision, title, brief, shape, author)
		VALUES (102, 2, 'P', 'b', 'task', 'ask')`)
	storetest.Exec(t, dbURL, `UPDATE task_plans SET latest = 2 WHERE task_id = 102`)
	backlog := store.TaskLane{Status: store.StatusBacklog}
	q := store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10, SplitApproval: true,
		PlanApproval: true}
	for _, c := range []struct {
		leave bool
		want  map[store.TaskLane][]int64
	}{
		{true, map[store.TaskLane][]int64{store.ApprovalLane: {102}, backlog: {101, 103, 104, 105, 106}}},
		{false, map[store.TaskLane][]int64{store.ApprovalLane: {101, 102}, backlog: {103, 104, 105, 106}}},
	} {
		q.LeaveKeptPlans = c.leave
		views, _, err := web.Tasks(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if got := laneIDs(q, views); !reflect.DeepEqual(got, c.want) {
			t.Errorf("LeaveKeptPlans %v: lanes = %v, want %v", c.leave, got, c.want)
		}
		for _, v := range views {
			if v.PlanKept != (v.Row.ID == 101) {
				t.Errorf("task %d PlanKept = %v, want %v", v.Row.ID, v.PlanKept, v.Row.ID == 101)
			}
		}
	}
}
