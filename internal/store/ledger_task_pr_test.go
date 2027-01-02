package store_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLedgerTaskPRRuns: the pull-request runs a task leads are its
// follow-ups, reviews and conflict runs whose Gordon task id is the
// task's, by name, each active unless finished; never another task's,
// nor the task's own agent run.
func TestLedgerTaskPRRuns(t *testing.T) {
	s, dbURL := storetest.Open(t)
	follow := run.Identity{Family: run.PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 88,
		GordonTaskID: 9}
	review := run.Identity{Family: run.PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4,
		HeadSHA: "abc12345", GordonTaskID: 9}
	conflict := run.Identity{Family: run.PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-11111111-22222222",
		HeadRef: "kelos/task-9", GordonTaskID: 9}
	other := run.Identity{Family: run.PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 5,
		HeadSHA: "abc12345", GordonTaskID: 10}
	implement := run.Identity{Family: run.TaskImplement, Project: "vigie", Workspace: "vigie", Variant: "v",
		TaskID: 9, GordonTaskID: 9}
	for _, id := range []run.Identity{follow, review, conflict, other, implement} {
		dec := prRun(id)
		dec.RequestKey = id.Name()
		recorded(t, s, "k"+id.Name(), dec.RequestKey, dec)
	}
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, conflict.Name())
	led := s.Ledger(ctx)
	want := []route.RunRecord{
		{Name: follow.Name(), Active: true, Family: run.PRFollowUp, TaskID: 9},
		{Name: review.Name(), Active: true, Family: run.PRReview, TaskID: 9},
		{Name: conflict.Name(), Family: run.PRConflict, TaskID: 9},
	}
	slices.SortFunc(want, func(a, b route.RunRecord) int { return strings.Compare(a.Name, b.Name) })
	got := led.TaskPRRuns(9)
	if led.Err != nil || !slices.Equal(got, want) {
		t.Fatalf("TaskPRRuns(9) = %+v (%v); want %+v", got, led.Err, want)
	}
	if none := led.TaskPRRuns(11); len(none) != 0 {
		t.Fatalf("a task leading no pull-request run has %+v", none)
	}
}

// TestLedgerTaskPRRunsKeepsTheError: a failed read leaves the error in
// Err and answers no run; a ledger already failed answers none without a
// query, its error kept.
func TestLedgerTaskPRRunsKeepsTheError(t *testing.T) {
	s, _ := storetest.Open(t)
	review := run.Identity{Family: run.PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4,
		HeadSHA: "abc12345", GordonTaskID: 9}
	dec := prRun(review)
	dec.RequestKey = review.Name()
	recorded(t, s, "k"+review.Name(), dec.RequestKey, dec)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	led := s.Ledger(cancelled)
	if got := led.TaskPRRuns(9); got != nil || !errors.Is(led.Err, context.Canceled) {
		t.Fatalf("TaskPRRuns = %+v, err %v; want none and the cancellation", got, led.Err)
	}
	failed := errors.New("an earlier read failed")
	led = s.Ledger(ctx)
	led.Err = failed
	if got := led.TaskPRRuns(9); got != nil || led.Err != failed {
		t.Fatalf("TaskPRRuns after an error = %+v, err %v; want none and %v", got, led.Err, failed)
	}
}
