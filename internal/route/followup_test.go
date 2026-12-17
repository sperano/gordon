package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// implicitRouter is the test router with implicit requests on.
func implicitRouter() route.Router {
	r := router()
	r.Config.Policy.ImplicitRequests = true
	return r
}

const implicitText = "<p>also cover the README</p>"

// closed is task 5, assigned to claude-opus, closed in Vikunja: done, or
// won't do with the Won't Do label.
func closed(labels ...string) *event.Task {
	t := fresh(5, 136, labels, "claude-opus")
	t.Done = true
	return t
}

// closedCases are the closed tasks a message is decided on, each with
// its row: done, won't do, and done with the labels that pick another
// path on an open task (the inert discuss label, pr open).
var closedCases = []struct {
	name   string
	task   *event.Task
	status string
}{
	{"done", closed(), route.StatusDone},
	{"won't do", closed(route.WontDoLabel), route.StatusWontDo},
	{"done with the inert discuss label", closed("discuss"), route.StatusDone},
	{"done with the pr open label", closed("pr open"), route.StatusDone},
	{"done, row still running", closed(), route.StatusRunning},
	{"done, row still in review", closed(), route.StatusReview},
	{"won't do, row still waiting on you", closed(route.WontDoLabel), route.StatusWaitingOnYou},
}

// TestCommandDoOnClosedTask: a do message sent on a closed task (done or
// won't do) is its start, refused as a start of a done task is
// (task-done): no run answers it, nothing is written, and the task's
// status stays closed. The owner asks, or files a new task.
func TestCommandDoOnClosedTask(t *testing.T) {
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, c.task, rowStatus(c.status))
			expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskDone)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Errorf("runs %+v, actions %v; want none", fd.Runs, keys(fd.Actions))
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none: the task stays closed", d.StatusChange)
			}
		})
	}
}

// TestFollowUpStatusFromTheRow: an owner's do message on a started task
// makes it running from a row waiting on the owner and from a pull
// request in review or ready to merge (the owner asks for a change); a
// running row stays as it is. On an idle row (backlog, queued) the do is
// the task's start, whose change makes it running from any status.
func TestFollowUpStatusFromTheRow(t *testing.T) {
	cases := []struct {
		status string
		// followUp is a follow-up's change (From names the started
		// statuses it applies from), else a start's (From empty).
		followUp bool
		from     bool
	}{
		{route.StatusWaitingOnYou, true, true},
		{route.StatusReview, true, true},
		{route.StatusReadyToMerge, true, true},
		{route.StatusRunning, true, false},
		{route.StatusBacklog, false, false},
		{route.StatusQueued, false, false},
	}
	for _, c := range cases {
		t.Run(c.status, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, fresh(5, 136, nil, "claude-opus"), rowStatus(c.status))
			want := run.TaskCommand
			if c.followUp {
				want = run.TaskFollowUp
			}
			if fd.Family != want || fd.Outcome != route.Dispatch {
				t.Fatalf("family %s %s/%q, want %s dispatched", fd.Family, fd.Outcome, fd.Reason, want)
			}
			ch := d.StatusChange
			if ch == nil || ch.Status != route.StatusRunning || ch.TaskID != 5 {
				t.Fatalf("status change %+v, want running of task 5", ch)
			}
			if !c.followUp && len(ch.From) != 0 {
				t.Fatalf("a start's change applies from %v, want any status", ch.From)
			}
			if got := slices.Contains(ch.From, c.status); got != c.from {
				t.Errorf("change applies from %s: %v (from %v), want %v", c.status, got, ch.From, c.from)
			}
		})
	}
}
