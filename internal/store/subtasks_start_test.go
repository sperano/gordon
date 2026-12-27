package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestGoAndStartApprovesAndStartsTheChain: an approve-subtasks with
// start's decision (the go, and its chain parent's row made running)
// commits both in one transaction: the proposals approved and the
// parent's row running, from which its chain steps.
func TestGoAndStartApprovesAndStartsTheChain(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusBacklog, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, false, proposed, proposed))
	dec := decide("a", true)
	dec.StatusChange = &route.StatusChange{TaskID: subtaskParent, Status: route.StatusRunning}
	dec.Families[0].Reason = route.ReasonChainStart
	complete(t, s, "a", dec)
	if got := taskStatus(t, dbURL, subtaskParent); got != route.StatusRunning {
		t.Errorf("parent status %s, want running", got)
	}
	var waiting, approvedCount int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FILTER (WHERE state = 'proposed'), count(*) FILTER (WHERE state = 'approved')
		FROM agent_subtasks WHERE parent = $1`, []any{subtaskParent}, &waiting, &approvedCount)
	if waiting != 0 || approvedCount != 2 {
		t.Errorf("%d proposals waiting, %d approved; want both approved", waiting, approvedCount)
	}
}
