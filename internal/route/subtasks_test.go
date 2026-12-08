package route_test

import (
	"maps"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestSettleSubtasks pins every outcome: a subtask is settled done,
// won't do, rejected, cancelled or waiting on the owner after a run, or
// blocked for good behind a sibling that settled without finishing;
// anything proposed, approved and not started, queued, running or in
// review is not.
func TestSettleSubtasks(t *testing.T) {
	sub := func(id int64, state, status string, ran bool, blockedBy ...int64) route.AgentSubtask {
		a := route.AgentSubtask{ID: id, State: state, Status: status, Ran: ran, BlockedBy: blockedBy}
		if status != "" {
			a.Subtask = 100 + id
		}
		return a
	}
	approved := route.ProposalApproved
	items := []route.AgentSubtask{
		sub(1, approved, route.StatusDone, true),
		sub(2, approved, route.StatusWontDo, false),
		sub(3, route.ProposalRejected, "", false),
		sub(4, approved, route.StatusBacklog, true),
		sub(5, approved, route.StatusWaitingOnYou, true),
		sub(6, approved, route.StatusBacklog, false, 4),    // behind a cancelled one: blocked
		sub(7, approved, route.StatusBacklog, false, 6),    // behind a blocked one: blocked
		sub(8, approved, route.StatusBacklog, false, 1, 3), // released: still to start
		sub(9, route.ProposalProposed, route.StatusBacklog, false),
		sub(10, approved, route.StatusRunning, true),
		sub(11, approved, route.StatusReview, true),
		sub(12, approved, route.StatusQueued, false),
		sub(13, approved, "", false),                    // not created yet
		sub(14, approved, route.StatusBacklog, true, 4), // started anyway: settles by its own status
		sub(15, route.ProposalProposed, "", false, 4),   // the owner decides first
		sub(16, route.ProposalFailed, "", false),        // its create-task dead-lettered
		sub(17, approved, "", false, 16),                // behind one never created: blocked
	}
	want := map[int64]route.SubtaskOutcome{1: route.OutcomeDone, 2: route.OutcomeWontDo, 3: route.OutcomeRejected,
		4: route.OutcomeCancelled, 5: route.OutcomeWaiting, 6: route.OutcomeBlocked, 7: route.OutcomeBlocked,
		8: "", 9: "", 10: "", 11: "", 12: "", 13: "", 14: route.OutcomeCancelled, 15: "",
		16: route.OutcomeNotCreated, 17: route.OutcomeBlocked}
	if got := route.SettleSubtasks(items); !maps.Equal(got, want) {
		t.Errorf("outcomes %v, want %v", got, want)
	}
}

// wakeState is task 5 with its fired wake 3: a done subtask and a
// rejected proposal.
func wakeState(task *event.Task) route.State {
	return route.State{Task: task, Wake: &route.FiredWake{ID: 3, Results: []route.WakeResult{
		{Proposal: 1, Title: "A", Mode: "do", Outcome: route.OutcomeDone, TaskID: 40, Subtask: 11},
		{Proposal: 2, Title: "B", Mode: "do", Outcome: route.OutcomeRejected},
	}}}
}

// TestWake: a fired wake posts its results once, and starts the task's
// next run named after the wake (a redelivered wake starts none), as a
// follow-up on the task's branch or a discuss answer without one; a
// task done or cancelled gets the results and no run.
func TestWake(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	name := "vik-5-sillage-wake-w3"
	for _, c := range []struct {
		name    string
		task    *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		branch  string
		family  run.Family
	}{
		{"follow-up", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusRunning), route.Dispatch, "",
			run.BranchPrefix + "5", run.VikunjaWake},
		{"discuss", inBucket("Doing", []string{"discuss"}, "claude-opus"), rowStatus(route.StatusWaitingOnYou),
			route.Dispatch, "", "", run.VikunjaWakeDiscuss},
		{"cancelled", inBucket("To-Do", nil, "claude-opus"), rowStatus(route.StatusBacklog), route.Ignore,
			route.ReasonWakeNoRun, "", run.VikunjaWake},
		{"done", &event.Task{ID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}},
			rowStatus(route.StatusDone), route.Ignore, route.ReasonWakeNoRun, "", run.VikunjaWake},
		{"redelivered", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusRunning,
			route.RunRecord{Name: name, Active: true, Exists: true, Family: run.VikunjaWake, TaskID: 5}),
			route.Duplicate, route.ReasonRunActive, "", run.VikunjaWake},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(gordonCmd(t, wake), wakeState(c.task), c.led)
			if len(d.Families) != 2 {
				t.Fatalf("families %+v, want the run's and the notice's", d.Families)
			}
			fd, note := d.Families[0], d.Families[1]
			expectFamily(t, fd, c.family, c.outcome, c.reason)
			if len(note.Actions) != 1 || note.Actions[0].Value != notice.SubtasksSettled ||
				note.Actions[0].Key != "post-notice:vikunja/task/5:subtasks-settled:3" {
				t.Errorf("notice %+v", note.Actions)
			}
			if c.outcome != route.Dispatch {
				return
			}
			if len(fd.Runs) != 1 || fd.Runs[0].Name != name || fd.Runs[0].Branch != c.branch {
				t.Errorf("runs %+v, want %s on %q", fd.Runs, name, c.branch)
			}
			if d.StatusChange == nil || d.StatusChange.Status != route.StatusRunning {
				t.Errorf("status %+v, want running", d.StatusChange)
			}
		})
	}
}

// TestWakeUnread: an unread wake retries; one the store does not hold
// is ignored.
func TestWakeUnread(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	st := route.State{Task: inBucket("Doing", nil, "claude-opus")}
	d := router().DecideAuthenticated(gordonCmd(t, wake), st, rowStatus(route.StatusRunning))
	expectFamily(t, d.Families[0], run.TaskCommand, route.Retry, route.ReasonStateUnavailable)
	st.Wake = &route.FiredWake{}
	d = router().DecideAuthenticated(gordonCmd(t, wake), st, rowStatus(route.StatusRunning))
	expectFamily(t, d.Families[0], run.TaskCommand, route.Ignore, route.ReasonNoWake)
}

// TestWakeOnlyGordons: a wake on any row but Gordon's own is malformed,
// whoever stored it.
func TestWakeOnlyGordons(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	d := router().DecideAuthenticated(cmd(t, wake), wakeState(inBucket("Doing", nil, "claude-opus")),
		rowStatus(route.StatusRunning))
	if d.Outcome != route.Reject || len(d.Families) != 0 {
		t.Errorf("decision %s/%s %+v, want a malformed reject", d.Outcome, d.Reason, d.Families)
	}
}

// gordonCmd is c as Gordon's own (synthetic) command row.
func gordonCmd(t *testing.T, c event.Command) event.Delivery {
	t.Helper()
	d := cmd(t, c)
	d.Headers = map[string]string{event.SyntheticHeader: "wake"}
	return d
}

// TestWakeText pins the results a wake run's prompt quotes.
func TestWakeText(t *testing.T) {
	got := route.WakeText(*wakeState(nil).Wake)
	want := "- A (do, task 40): done: done\n" +
		"- B (do, never created): rejected: rejected by the owner: never started\n"
	if got != want {
		t.Errorf("text %q, want %q", got, want)
	}
	failed := route.FiredWake{Results: []route.WakeResult{{Title: "C", Mode: "discuss",
		Outcome: route.OutcomeNotCreated, Reason: "vikunja answered 500"}}}
	want = "- C (discuss, never created): not_created: could not be created: vikunja answered 500\n"
	if got := route.WakeText(failed); got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}
