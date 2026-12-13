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

// TestVikunjaCommentReadsNothing: a Vikunja comment is not routed, so
// the worker reads no state for it, whatever implicit requests say.
func TestVikunjaCommentReadsNothing(t *testing.T) {
	cases := []struct {
		name string
		r    route.Router
		body string
	}{
		{"implicit on", implicitRouter(), implicitText},
		{"explicit request", router(), "<p>/gordon go</p>"},
		{"one-word command", router(), "<p>/gordon start</p>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(comment(t, task(5, 136, nil), 9, c.body, "eric"))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.r.Reads(ev); got != (route.Reads{}) {
				t.Errorf("reads %+v, want none", got)
			}
		})
	}
}

// closed is task 5, assigned to claude-opus, closed in Vikunja: done, or
// won't do with the Won't Do label.
func closed(labels ...string) *event.Task {
	t := fresh(5, 136, labels, "claude-opus")
	t.Done = true
	return t
}

// closedCases are the closed tasks an explicit request is answered on,
// each with its row: done, won't do, and done with the labels that pick
// another mode on an open task (discuss, pr open).
var closedCases = []struct {
	name   string
	task   *event.Task
	status string
}{
	{"done", closed(), route.StatusDone},
	{"won't do", closed(route.WontDoLabel), route.StatusWontDo},
	{"done discuss task", closed("discuss"), route.StatusDone},
	{"done with the pr open label", closed("pr open"), route.StatusDone},
	{"done, row still running", closed(), route.StatusRunning},
	{"done, row still in review", closed(), route.StatusReview},
	{"won't do, row still waiting on you", closed(route.WontDoLabel), route.StatusWaitingOnYou},
}

// TestCommandDoOnClosedTask: a do message sent on a closed task (done or
// won't do) gets a read-only answer without the task's branch, its start
// notice and no reaction, and leaves the task's status closed.
func TestCommandDoOnClosedTask(t *testing.T) {
	const runName = "vik-5-sillage-followup-msg42"
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, c.task, rowStatus(c.status))
			expectFamily(t, fd, run.TaskFollowUpAnswer, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != runName || fd.Runs[0].Branch != "" {
				t.Fatalf("runs %+v, want %s without a branch", fd.Runs, runName)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + runName, "post-notice:vikunja/task/5:start:" + runName}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none: the task stays closed", d.StatusChange)
			}
		})
	}
}

// TestExplicitRequestOnClosedTaskStillGated: a closed task answers only
// where an open one would: the no-agent label and the assignees still
// refuse a do message, which writes nothing.
func TestExplicitRequestOnClosedTaskStillGated(t *testing.T) {
	unassigned := closed()
	unassigned.Assignees = nil
	twoAgents := closed()
	twoAgents.Assignees = []string{"claude-opus", "gpt-sol"}
	cases := []struct {
		name    string
		task    *event.Task
		outcome route.Outcome
		reason  string
	}{
		{"no-agent", closed("no-agent"), route.Ignore, route.ReasonNoAgentLabel},
		{"unassigned", unassigned, route.Ignore, route.ReasonNoAgentAssignee},
		{"two agents", twoAgents, route.Conflict, route.ReasonMultipleAgents},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, do := decideDo(t, router(), messageID, c.task, rowStatus(route.StatusDone))
			expectFamily(t, do, run.TaskFollowUpAnswer, c.outcome, c.reason)
			if len(do.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("do actions %v, status %+v; want none", keys(do.Actions), d.StatusChange)
			}
		})
	}
}

// TestFollowUpStatusFromTheRow: an owner's do message on an open task
// makes it running from an idle row and from a pull request in review or
// ready to merge (the owner asks for a change); a running row stays as it
// is.
func TestFollowUpStatusFromTheRow(t *testing.T) {
	moves := map[string]bool{
		route.StatusBacklog: true, route.StatusQueued: true, route.StatusWaitingOnYou: true,
		route.StatusReview: true, route.StatusReadyToMerge: true, route.StatusRunning: false,
	}
	for status, want := range moves {
		t.Run(status, func(t *testing.T) {
			d, _ := decideDo(t, router(), messageID, fresh(5, 136, nil, "claude-opus"), rowStatus(status))
			c := d.StatusChange
			if c == nil || c.Status != route.StatusRunning || c.TaskID != 5 {
				t.Fatalf("status change %+v, want running of task 5", c)
			}
			if got := slices.Contains(c.From, status); got != want {
				t.Errorf("change applies from %s: %v (from %v), want %v", status, got, c.From, want)
			}
		})
	}
}
