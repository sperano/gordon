package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestWakeNoRunWaitsOnOwner: a wake that starts no run (the owner held
// the task with no-agent or took its agent away before it fired, or the
// wake's run exists and ended) still posts its results and leaves the
// task waiting on the owner, from queued or running (the end of the run
// that asked for the wake left it running); a wake whose run is still
// active leaves the status to that run.
func TestWakeNoRunWaitsOnOwner(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	name := "vik-5-sillage-wake-w3"
	ended := route.RunRecord{Name: name, Exists: true, Family: run.TaskWake, TaskID: 5}
	active := ended
	active.Active = true
	waiting := &route.StatusChange{TaskID: 5, Status: route.StatusWaitingOnYou,
		From: []string{route.StatusQueued, route.StatusRunning}}
	for _, c := range []struct {
		name    string
		task    *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		want    *route.StatusChange
	}{
		{"no-agent", inBucket("Doing", []string{"no-agent"}, "claude-opus"), rowStatus(route.StatusRunning),
			route.Ignore, route.ReasonWakeNoRun, waiting},
		{"no assignee", inBucket("Doing", nil), rowStatus(route.StatusRunning),
			route.Ignore, route.ReasonWakeNoRun, waiting},
		{"queued", inBucket("Doing", []string{"no-agent"}, "claude-opus"), rowStatus(route.StatusQueued),
			route.Ignore, route.ReasonWakeNoRun, waiting},
		{"run ended", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusRunning, ended),
			route.Duplicate, route.ReasonRunExists, waiting},
		{"run active", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusRunning, active),
			route.Duplicate, route.ReasonRunActive, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(gordonCmd(t, wake), wakeState(c.task), c.led)
			if len(d.Families) != 2 {
				t.Fatalf("families %+v, want the run's and the notice's", d.Families)
			}
			expectFamily(t, d.Families[0], run.TaskWake, c.outcome, c.reason)
			if note := d.Families[1]; len(note.Actions) != 1 || note.Actions[0].Value != notice.SubtasksSettled {
				t.Errorf("notice %+v, want the results posted", note.Actions)
			}
			if !sameChange(d.StatusChange, c.want) {
				t.Errorf("status %+v, want %+v", d.StatusChange, c.want)
			}
		})
	}
}

// sameChange compares two status changes' task, status and from.
func sameChange(got, want *route.StatusChange) bool {
	if got == nil || want == nil {
		return got == want
	}
	return got.TaskID == want.TaskID && got.Status == want.Status && slices.Equal(got.From, want.From) &&
		got.Seed == nil && !got.UnlessWaking
}

// TestWakeInReviewKeepsTheStatus: a wake on a task whose pull request is
// open, in review or ready to merge, starts its run on the task's branch
// and leaves the status as it is.
func TestWakeInReviewKeepsTheStatus(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	for _, status := range []string{route.StatusReview, route.StatusReadyToMerge} {
		d := router().DecideAuthenticated(gordonCmd(t, wake), wakeState(inBucket("Doing", nil, "claude-opus")),
			rowStatus(status))
		expectFamily(t, d.Families[0], run.TaskWake, route.Dispatch, "")
		if runs := d.Families[0].Runs; len(runs) != 1 || runs[0].Branch != run.LegacyBranchPrefix+"5" {
			t.Errorf("%s: runs %+v, want one on %s5", status, runs, run.LegacyBranchPrefix)
		}
		if d.StatusChange != nil {
			t.Errorf("%s: status change %+v, want none", status, d.StatusChange)
		}
	}
}
