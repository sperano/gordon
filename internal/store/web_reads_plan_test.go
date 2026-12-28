package store_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// unapprovedPlan records a one-task plan revision 1 for task, approved when
// approved is set.
func unapprovedPlan(t *testing.T, dbURL string, task int64, approved bool) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO plan_revisions (task_id, revision, title, brief, shape, author)
		VALUES ($1, 1, 'P', 'b', 'task', 'ask')`, task)
	if approved {
		storetest.Exec(t, dbURL, `INSERT INTO task_plans (task_id, latest, approved_revision, approved_by, approved_at,
			resolved) VALUES ($1, 1, 1, 'k', now(), '{}')`, task)
		return
	}
	storetest.Exec(t, dbURL, `INSERT INTO task_plans (task_id, latest) VALUES ($1, 1)`, task)
}

// planningState records task's latest planning request in state.
func planningState(t *testing.T, dbURL string, task int64, state string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO task_planning (task_id, request, state) VALUES ($1, 'r', $2)`, task, state)
}

// recordRun records a run of task in family, finished.
func recordRun(t *testing.T, dbURL string, task int64, family run.Family) {
	t.Helper()
	name := "run-" + string(family)
	inbox := seedInboxRow(t, dbURL, "seed/"+name)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
		VALUES ($1, $2, 'r', $3, jsonb_build_object('task_id', $4::bigint), '{}', 'finished')`,
		name, string(family), inbox, task)
}

// planApprovalTasks sets tasks 101 to 114 up for the PlanApproval tests
// (updated i minutes after the base, task 101 + i), each with an
// unapproved plan but where said:
//
//	101 backlog                 awaits
//	102 backlog, plan approved
//	103 waiting on the owner    awaits
//	104 in review
//	105 backlog, Session planning
//	106 backlog, request waiting for its Session
//	107 backlog, request answered needing the owner's answer: awaits
//	108 done
//	109 backlog, an ask task
//	110 backlog, a proposed subtask with no plan: awaits
//	111 backlog, snoozed
//	112 backlog, deleted
//	113 backlog, request answered with the plan:             awaits
//	114 backlog, a run of it recorded (a finished follow-up)
func planApprovalTasks(t *testing.T) (*store.Store, string) {
	t.Helper()
	owner, web, dbURL := webStore(t)
	var rows []store.TaskRow
	for id := int64(107); id <= 114; id++ {
		rows = append(rows, taskRow(id, store.StatusBacklog))
	}
	if _, err := owner.SeedTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	status := map[int64]store.TaskStatus{103: store.StatusWaitingOnYou, 104: store.StatusReview, 108: store.StatusDone}
	for id := int64(101); id <= 114; id++ {
		st, ok := status[id]
		if !ok {
			st = store.StatusBacklog
		}
		setTask(t, dbURL, id, st, "gordon", int(id-100))
		if id != 110 {
			unapprovedPlan(t, dbURL, id, id == 102)
		}
	}
	planningState(t, dbURL, 105, "planning")
	planningState(t, dbURL, 106, "waiting")
	planningState(t, dbURL, 107, "needs_answer")
	planningState(t, dbURL, 113, "plan_ready")
	recordRun(t, dbURL, 114, run.TaskFollowUp)
	storetest.Exec(t, dbURL, `UPDATE tasks SET mode = 'ask' WHERE id = 109`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_until = now() + interval '1 hour' WHERE id = 111`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = 112`)
	proposeSubtasks(t, dbURL, []proposal{{110, "proposed"}})
	return web, dbURL
}

// inboxQuery is the inbox's query of the PlanApproval tests.
var inboxQuery = store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog, store.StatusWaitingOnYou,
	store.StatusReview}, Limit: 10, Actionable: true, SplitApproval: true, ApprovalAnyStatus: true, PlanApproval: true}

// laneIDs are views' task ids by q's lane, each lane's sorted.
func laneIDs(q store.TaskQuery, views []store.TaskView) map[store.TaskLane][]int64 {
	out := map[store.TaskLane][]int64{}
	for _, v := range views {
		lane := q.LaneOf(v)
		out[lane] = append(out[lane], v.Row.ID)
	}
	for _, ids := range out {
		slices.Sort(ids)
	}
	return out
}

// TestWebTasksPlanApproval: with PlanApproval, a task whose plan waits
// for the owner's go is in the approval lane beside the proposed
// subtasks, whatever its status, and in no status lane; an approved
// plan, a started or closed task, a task with a run recorded, a planning
// request under way, an ask task, a snoozed or a deleted task is not.
func TestWebTasksPlanApproval(t *testing.T) {
	web, _ := planApprovalTasks(t)
	views, totals, err := web.Tasks(ctx, inboxQuery)
	if err != nil {
		t.Fatal(err)
	}
	backlog, review := store.TaskLane{Status: store.StatusBacklog}, store.TaskLane{Status: store.StatusReview}
	want := map[store.TaskLane][]int64{store.ApprovalLane: {101, 103, 107, 110, 113},
		backlog: {102, 105, 106, 109, 114}, review: {104}}
	if got := laneIDs(inboxQuery, views); !reflect.DeepEqual(got, want) {
		t.Errorf("lanes = %v, want %v", got, want)
	}
	wantTotals := map[store.TaskLane]int{store.ApprovalLane: 5, backlog: 5, review: 1}
	if !reflect.DeepEqual(totals, wantTotals) {
		t.Errorf("totals = %v, want %v", totals, wantTotals)
	}
	var planned []int64
	for _, v := range views {
		if v.PlanAwaitingApproval {
			planned = append(planned, v.Row.ID)
		}
	}
	slices.Sort(planned)
	if want := []int64{101, 103, 107, 113}; !reflect.DeepEqual(planned, want) {
		t.Errorf("PlanAwaitingApproval = %v, want %v (not the subtask 110)", planned, want)
	}
}

// TestWebTasksPlanApprovalLimit: the approval lane's limit takes its most
// recently changed task, a proposed subtask or a plan alike.
func TestWebTasksPlanApprovalLimit(t *testing.T) {
	// newestMinutes is past every fixture task's update.
	const newestMinutes = 60
	cases := []struct {
		name   string
		newest int64
		status store.TaskStatus
	}{
		{"a proposed subtask newest", 110, store.StatusBacklog},
		{"a plan newest", 103, store.StatusWaitingOnYou},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			web, dbURL := planApprovalTasks(t)
			setTask(t, dbURL, c.newest, c.status, "gordon", newestMinutes)
			q := inboxQuery
			q.Statuses, q.Limit = []store.TaskStatus{store.StatusWaitingOnYou}, 1
			views, totals, err := web.Tasks(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if got := taskIDs(views); !reflect.DeepEqual(got, []int64{c.newest}) {
				t.Errorf("Tasks = %v, want [%d] (the approval lane's most recent)", got, c.newest)
			}
			if want := map[store.TaskLane]int{store.ApprovalLane: 5}; !reflect.DeepEqual(totals, want) {
				t.Errorf("totals = %v, want %v", totals, want)
			}
		})
	}
}

// TestWebTasksWithoutPlanApproval: without it (the board's read), a task
// whose plan waits stays in its status's lane and only the proposed
// subtask awaits approval; the view still says its plan waits.
func TestWebTasksWithoutPlanApproval(t *testing.T) {
	web, _ := planApprovalTasks(t)
	q := inboxQuery
	q.PlanApproval = false
	views, _, err := web.Tasks(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	backlog, review := store.TaskLane{Status: store.StatusBacklog}, store.TaskLane{Status: store.StatusReview}
	want := map[store.TaskLane][]int64{store.ApprovalLane: {110}, backlog: {101, 102, 105, 106, 107, 109, 113, 114},
		{Status: store.StatusWaitingOnYou}: {103}, review: {104}}
	if got := laneIDs(q, views); !reflect.DeepEqual(got, want) {
		t.Errorf("lanes = %v, want %v", got, want)
	}
	for _, v := range views {
		if v.Row.ID == 101 && !v.PlanAwaitingApproval {
			t.Errorf("task 101's PlanAwaitingApproval = false, want true")
		}
	}
}

// TestWebTaskViewPlanAwaitingApprovalByStatus: a do task's unapproved
// plan waits for the owner in the statuses approve-plan accepts only.
func TestWebTaskViewPlanAwaitingApprovalByStatus(t *testing.T) {
	_, web, dbURL := webStore(t)
	unapprovedPlan(t, dbURL, 101, false)
	want := map[store.TaskStatus]bool{store.StatusBacklog: true, store.StatusWaitingOnYou: true,
		store.StatusQueued: false, store.StatusRunning: false, store.StatusReview: false,
		store.StatusReadyToMerge: false, store.StatusDone: false, store.StatusWontDo: false}
	for status, awaits := range want {
		setTask(t, dbURL, 101, status, "gordon", 0)
		v, err := web.TaskView(ctx, 101)
		if err != nil {
			t.Fatal(err)
		}
		if v.PlanAwaitingApproval != awaits {
			t.Errorf("%s: PlanAwaitingApproval = %v, want %v", status, v.PlanAwaitingApproval, awaits)
		}
	}
	v, err := web.TaskView(ctx, 102)
	if err != nil {
		t.Fatal(err)
	}
	if v.PlanAwaitingApproval {
		t.Error("task 102 without a plan: PlanAwaitingApproval = true, want false")
	}
}

// TestPlanRunFamiliesAreTheTaskFamilies: the runs that keep a plan out of
// the inbox are those approve-plan refuses as in progress.
func TestPlanRunFamiliesAreTheTaskFamilies(t *testing.T) {
	quoted := make([]string, len(run.TaskFamilies))
	for i, f := range run.TaskFamilies {
		quoted[i] = "'" + string(f) + "'"
	}
	if want := strings.Join(quoted, ", "); store.PlanRunFamilies != want {
		t.Errorf("PlanRunFamilies = %s, want %s", store.PlanRunFamilies, want)
	}
}
