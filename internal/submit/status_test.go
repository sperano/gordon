package submit

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

type statusCall struct {
	inboxID int64
	change  route.StatusChange
}

type fakeRunStatus struct {
	calls []statusCall
	err   error
}

func (f *fakeRunStatus) ChangeRunStatus(_ context.Context, inboxID int64, c route.StatusChange) error {
	f.calls = append(f.calls, statusCall{inboxID, c})
	return f.err
}

// TestRunStatus: a task's run that ended leaves its queued or running
// task waiting on the owner, or in review while its pull request is open
// (the store checks ReviewIfPROpen), unless it waits for its subtasks
// (the store checks UnlessWaking); one a limit stopped queues its
// running task, whatever its pull request;
// a run of no task, or of a family that is not the task's own (a review),
// changes nothing.
func TestRunStatus(t *testing.T) {
	succeeded := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseSucceeded}}
	failed := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed}}
	limited := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed, Results: map[string]string{kelos.ResultLimitType: "weekly"}}}
	waiting := route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}, UnlessWaking: true, ReviewIfPROpen: true}
	done := route.StatusChange{TaskID: 5, Status: route.StatusDone, From: []string{route.StatusQueued, route.StatusRunning}}
	queued := route.StatusChange{TaskID: 5, Status: route.StatusQueued, From: []string{route.StatusRunning}}
	for _, c := range []struct {
		name   string
		family run.Family
		task   int64
		kt     kelos.Task
		want   []statusCall
	}{
		{"triage succeeded", run.AlertTriage, 5, succeeded, []statusCall{{3, done}}},
		{"triage failed", run.AlertTriage, 5, failed, []statusCall{{3, waiting}}},
		{"triage limit stop", run.AlertTriage, 5, limited, []statusCall{{3, queued}}},
		{"triage missing status", run.AlertTriage, 5, kelos.Task{}, []statusCall{{3, waiting}}},
		{"implementation succeeded", run.TaskImplement, 5, succeeded, []statusCall{{3, waiting}}},
		{"implementation failed", run.TaskImplement, 5, failed, []statusCall{{3, waiting}}},
		{"follow-up succeeded", run.TaskFollowUp, 5, succeeded, []statusCall{{3, waiting}}},
		{"wake succeeded", run.TaskWake, 5, succeeded, []statusCall{{3, waiting}}},
		{"limit stop", run.TaskImplement, 5, limited, []statusCall{{3, queued}}},
		{"review", run.PRReview, 5, succeeded, nil},
		{"post-merge step", run.PostMergeSteps, 5, succeeded, nil},
		{"no task", run.TaskImplement, 0, succeeded, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRunStatus{}
			r := store.ObservedRun{Name: "vik-5-gordon-impl-opus", InboxID: 3, Family: c.family, TaskID: c.task}
			if err := (&RunStatus{Store: f}).Finished(context.Background(), r, c.kt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.calls, c.want) {
				t.Fatalf("changes %+v, want %+v", f.calls, c.want)
			}
		})
	}
}

// TestRunStatusFailure: a failed write is returned, so the observer
// tells the hook again.
func TestRunStatusFailure(t *testing.T) {
	boom := errors.New("boom")
	r := store.ObservedRun{Name: "vik-5-gordon-impl-opus", InboxID: 3, Family: run.TaskImplement, TaskID: 5}
	err := (&RunStatus{Store: &fakeRunStatus{err: boom}}).Finished(context.Background(), r,
		kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseSucceeded}})
	if !errors.Is(err, boom) {
		t.Fatalf("Finished = %v, want %v", err, boom)
	}
}
