package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// TestWebTasksOnlyAwaitingApproval: the query keeps only the open tasks
// whose proposal is still proposed, whatever their status, the most
// recently changed first within each status.
func TestWebTasksOnlyAwaitingApproval(t *testing.T) {
	_, web, dbURL := webStore(t)
	for i, v := range []int64{101, 102, 103, 104, 105, 106} {
		setTask(t, dbURL, v, store.StatusBacklog, "gordon", i)
	}
	setTask(t, dbURL, 104, store.StatusDone, "gordon", 3)
	setTask(t, dbURL, 106, store.StatusWaitingOnYou, "gordon", 5)
	proposeSubtasks(t, dbURL, []proposal{{102, "proposed"}, {103, "approved"}, {104, "proposed"}, {105, "proposed"},
		{106, "proposed"}})
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog,
		store.StatusWaitingOnYou, store.StatusDone}, Limit: 10, OnlyAwaitingApproval: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vikunjaIDs(views), []int64{105, 102, 106}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tasks awaiting approval = %v, want %v (not 101 without a proposal, approved 103 or done 104)",
			got, want)
	}
}
