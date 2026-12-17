package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// approvalAnyStatusTasks sets tasks 101 to 106 up for the
// ApprovalAnyStatus tests: backlog 102, 103 (approved) and 105
// (proposed), done 104 (proposed), waiting on the owner 106 (proposed)
// and 101 (no proposal), the most recently changed.
func approvalAnyStatusTasks(t *testing.T) *store.Store {
	t.Helper()
	_, web, dbURL := webStore(t)
	for i, v := range []int64{101, 102, 103, 104, 105, 106} {
		setTask(t, dbURL, v, store.StatusBacklog, "gordon", i)
	}
	setTask(t, dbURL, 104, store.StatusDone, "gordon", 3)
	setTask(t, dbURL, 106, store.StatusWaitingOnYou, "gordon", 5)
	setTask(t, dbURL, 101, store.StatusWaitingOnYou, "gordon", 6)
	proposeSubtasks(t, dbURL, []proposal{{102, "proposed"}, {103, "approved"}, {104, "proposed"}, {105, "proposed"},
		{106, "proposed"}})
	return web
}

// TestWebTasksApprovalAnyStatus: one read has the selected statuses'
// tasks and the open tasks still proposed whatever their status, the
// latter counted in the approval lane.
func TestWebTasksApprovalAnyStatus(t *testing.T) {
	web := approvalAnyStatusTasks(t)
	views, totals, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusWaitingOnYou},
		Limit: 10, SplitApproval: true, ApprovalAnyStatus: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vikunjaIDs(views), []int64{105, 102, 101, 106}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tasks = %v, want %v (not approved 103 or done 104)", got, want)
	}
	want := map[store.TaskLane]int{store.ApprovalLane: 3, {Status: store.StatusWaitingOnYou}: 1}
	if !reflect.DeepEqual(totals, want) {
		t.Errorf("totals = %v, want %v", totals, want)
	}
}

// TestWebTasksWithoutApprovalAnyStatus: without it, a task awaiting
// approval whose status is not selected is left out.
func TestWebTasksWithoutApprovalAnyStatus(t *testing.T) {
	web := approvalAnyStatusTasks(t)
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusWaitingOnYou},
		Limit: 10, SplitApproval: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vikunjaIDs(views), []int64{101, 106}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tasks = %v, want %v", got, want)
	}
}
