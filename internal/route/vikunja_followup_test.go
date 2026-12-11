package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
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

// TestImplicitTaskCommentModes: with implicit requests on, an owner
// comment without the trigger on an agent-assigned task starts the same
// run, with the same writes, a `/gordon` comment would, in each mode: a
// follow-up on the branch once the task row shows its start happened or
// its pull request is open, never from the in-progress label.
func TestImplicitTaskCommentModes(t *testing.T) {
	const branch = "kelos/vikunja-5"
	cases := []struct {
		name   string
		labels []string
		status string
		family run.Family
		branch string
		talk   bool
	}{
		{"answer", nil, "", run.VikunjaFollowUpAnswer, "", false},
		{"answer on a backlog row", nil, route.StatusBacklog, run.VikunjaFollowUpAnswer, "", false},
		{"answer on a queued row", nil, route.StatusQueued, run.VikunjaFollowUpAnswer, "", false},
		{"answer on a done row", nil, route.StatusDone, run.VikunjaFollowUpAnswer, "", false},
		{"the in-progress label is not read", []string{"in progress"}, route.StatusBacklog, run.VikunjaFollowUpAnswer, "", false},
		{"follow-up while running", nil, route.StatusRunning, run.VikunjaFollowUp, branch, false},
		{"follow-up in review", nil, route.StatusReview, run.VikunjaFollowUp, branch, false},
		{"follow-up waiting on the owner", nil, route.StatusWaitingOnYou, run.VikunjaFollowUp, branch, false},
		{"follow-up with the pr open label", []string{"pr open"}, route.StatusBacklog, run.VikunjaFollowUp, branch, false},
		{"discuss", []string{"discuss"}, route.StatusRunning, run.VikunjaFollowUpDiscuss, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			const runName = "vik-5-sillage-followup-cmt9"
			led := replay.Ledger{}
			if c.status != "" {
				led = rowStatus(c.status)
			}
			d := implicitRouter().Decide(comment(t, task(5, 136, c.labels, "claude-opus"), 9, implicitText, "eric"),
				route.State{Task: fresh(5, 136, c.labels, "claude-opus")}, led)
			fd := family(t, d)
			expectFamily(t, fd, c.family, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != runName || fd.Runs[0].Branch != c.branch {
				t.Fatalf("runs %+v, want %s on %q", fd.Runs, runName, c.branch)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + runName, "react:vikunja/comment/9:eyes"}
			if c.talk {
				want = append(want, "react:vikunja/comment/9:speech_balloon")
			}
			want = append(want, "post-notice:vikunja/task/5:start:"+runName)
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
		})
	}
}

// TestImplicitTaskCommentIgnoredSilently: an owner comment without the
// trigger that fails a condition gets no 👀 and no unanswered notice.
func TestImplicitTaskCommentIgnoredSilently(t *testing.T) {
	done := fresh(5, 136, nil, "claude-opus")
	done.Done = true
	wontDo := fresh(5, 136, []string{route.WontDoLabel}, "claude-opus")
	wontDo.Done = true
	cases := []struct {
		name    string
		r       route.Router
		sent    map[string]any
		doer    string
		now     *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"flag off", router(), task(5, 136, nil, "claude-opus"), "eric", fresh(5, 136, nil, "claude-opus"), replay.Ledger{},
			route.Ignore, route.ReasonNotARequest},
		{"not the owner", implicitRouter(), task(5, 136, nil, "claude-opus"), "mallory", fresh(5, 136, nil, "claude-opus"),
			replay.Ledger{}, route.Ignore, route.ReasonNotARequest},
		{"unconfigured project", implicitRouter(), task(5, 99, nil, "claude-opus"), "eric", fresh(5, 99, nil, "claude-opus"),
			replay.Ledger{}, route.Ignore, route.ReasonNotARequest},
		{"moved out since", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", fresh(5, 99, nil, "claude-opus"),
			replay.Ledger{}, route.Ignore, route.ReasonProjectNotConfigured},
		{"unassigned", implicitRouter(), task(5, 136, nil), "eric", fresh(5, 136, nil), replay.Ledger{},
			route.Ignore, route.ReasonNoAgentAssignee},
		{"two agents", implicitRouter(), task(5, 136, nil, "claude-opus", "gpt-sol"), "eric",
			fresh(5, 136, nil, "claude-opus", "gpt-sol"), replay.Ledger{}, route.Ignore, route.ReasonMultipleAgents},
		{"done", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", done, replay.Ledger{},
			route.Ignore, route.ReasonTaskDone},
		{"won't do", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", wontDo, rowStatus(route.StatusWontDo),
			route.Ignore, route.ReasonTaskDone},
		{"no-agent", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", fresh(5, 136, []string{"no-agent"}, "claude-opus"),
			replay.Ledger{}, route.Ignore, route.ReasonNoAgentLabel},
		{"already handled", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", nil,
			replay.Ledger{Requests: []string{"vikunja/comment/9"}}, route.Duplicate, route.ReasonRequestHandled},
		{"state unavailable", implicitRouter(), task(5, 136, nil, "claude-opus"), "eric", nil, replay.Ledger{},
			route.Retry, route.ReasonStateUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.Decide(comment(t, c.sent, 9, implicitText, c.doer), route.State{Task: c.now}, c.led)
			expect(t, d, c.outcome, c.reason)
			if len(d.Families) != 0 {
				t.Errorf("families %+v, want none: no 👀, no notice", d.Families)
			}
		})
	}
}

// TestExplicitTaskCommentUnchangedByImplicit: a `/gordon` comment on an
// unassigned task still gets its 👀 and unanswered notice.
func TestExplicitTaskCommentUnchangedByImplicit(t *testing.T) {
	d := implicitRouter().Decide(comment(t, task(5, 136, nil), 9, "<p>/gordon go</p>", "eric"),
		route.State{Task: fresh(5, 136, nil)}, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.VikunjaFollowUpAnswer, route.Ignore, route.ReasonNoAgentAssignee)
	want := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + route.ReasonNoAgentAssignee}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

// TestImplicitTaskCommentReads: the fresh task is read for an owner
// comment without the trigger only while implicit requests are on, on a
// configured project.
func TestImplicitTaskCommentReads(t *testing.T) {
	cases := []struct {
		name string
		r    route.Router
		sent map[string]any
		doer string
		want route.Reads
	}{
		{"on", implicitRouter(), task(5, 136, nil), "eric", route.Reads{Task: 5, OwnerRequest: true}},
		{"flag off", router(), task(5, 136, nil), "eric", route.Reads{}},
		{"not the owner", implicitRouter(), task(5, 136, nil), "mallory", route.Reads{}},
		{"unconfigured project", implicitRouter(), task(5, 99, nil), "eric", route.Reads{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(comment(t, c.sent, 9, implicitText, c.doer))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.r.Reads(ev); got != c.want {
				t.Errorf("reads %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestImplicitVikunjaRequest: the predicate the reconciliation shares.
func TestImplicitVikunjaRequest(t *testing.T) {
	r := implicitRouter()
	assigned := *fresh(5, 136, nil, "claude-opus")
	done := assigned
	done.Done = true
	cases := []struct {
		name         string
		r            route.Router
		author, body string
		t            event.Task
		want         bool
	}{
		{"owner on an assigned task", r, "eric", implicitText, assigned, true},
		{"explicit request", r, "eric", "<p>/gordon go</p>", assigned, false},
		{"other author", r, "mallory", implicitText, assigned, false},
		{"done", r, "eric", implicitText, done, false},
		{"unassigned", r, "eric", implicitText, *fresh(5, 136, nil), false},
		{"flag off", router(), "eric", implicitText, assigned, false},
	}
	for _, c := range cases {
		if got := c.r.ImplicitVikunjaRequest(c.author, c.body, c.t); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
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

// TestExplicitTaskCommentOnClosedTask: a `/gordon` comment sent on a
// closed task (done or won't do) gets a read-only answer without the
// task's branch, its 👀 and start notice, and leaves the task's status
// closed.
func TestExplicitTaskCommentOnClosedTask(t *testing.T) {
	const runName = "vik-5-sillage-followup-cmt9"
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			sent := task(5, 136, c.task.Labels, "claude-opus")
			sent["done"] = true
			d := router().Decide(comment(t, sent, 9, "<p>/gordon why this way?</p>", "eric"),
				route.State{Task: c.task}, rowStatus(c.status))
			fd := family(t, d)
			expectFamily(t, fd, run.VikunjaFollowUpAnswer, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != runName || fd.Runs[0].Branch != "" {
				t.Fatalf("runs %+v, want %s without a branch", fd.Runs, runName)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + runName, "react:vikunja/comment/9:eyes",
				"post-notice:vikunja/task/5:start:" + runName}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none: the task stays closed", d.StatusChange)
			}
		})
	}
}

// TestCommandDoOnClosedTask: a do message on a closed task is answered
// as its `/gordon` comment is: read-only, its start notice and no
// reaction, the status left closed.
func TestCommandDoOnClosedTask(t *testing.T) {
	const runName = "vik-5-sillage-followup-msg42"
	for _, c := range closedCases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, c.task, rowStatus(c.status))
			expectFamily(t, fd, run.VikunjaFollowUpAnswer, route.Dispatch, "")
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
// refuse a `/gordon` comment and a do message.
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
			sent := task(5, 136, c.task.Labels, c.task.Assignees...)
			sent["done"] = true
			fd := family(t, router().Decide(comment(t, sent, 9, "<p>/gordon why?</p>", "eric"),
				route.State{Task: c.task}, rowStatus(route.StatusDone)))
			expectFamily(t, fd, run.VikunjaFollowUpAnswer, c.outcome, c.reason)
			want := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + c.reason}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("comment actions %v, want %v", got, want)
			}
			d, do := decideDo(t, router(), messageID, c.task, rowStatus(route.StatusDone))
			expectFamily(t, do, run.VikunjaFollowUpAnswer, c.outcome, c.reason)
			if len(do.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("do actions %v, status %+v; want none", keys(do.Actions), d.StatusChange)
			}
		})
	}
}

// TestFollowUpStatusFromTheRow: an owner's request on an open task (a
// `/gordon` comment, an implicit one, a do message) makes it running from
// an idle row and from a pull request in review or ready to merge (the
// owner asks for a change); a running row stays as it is.
func TestFollowUpStatusFromTheRow(t *testing.T) {
	sent := func() map[string]any { return task(5, 136, nil, "claude-opus") }
	decide := map[string]func(t *testing.T, led replay.Ledger) route.Decision{
		"explicit comment": func(t *testing.T, led replay.Ledger) route.Decision {
			return router().Decide(comment(t, sent(), 9, "<p>/gordon change this</p>", "eric"),
				route.State{Task: fresh(5, 136, nil, "claude-opus")}, led)
		},
		"implicit comment": func(t *testing.T, led replay.Ledger) route.Decision {
			return implicitRouter().Decide(comment(t, sent(), 9, implicitText, "eric"),
				route.State{Task: fresh(5, 136, nil, "claude-opus")}, led)
		},
		"do message": func(t *testing.T, led replay.Ledger) route.Decision {
			d, _ := decideDo(t, router(), messageID, fresh(5, 136, nil, "claude-opus"), led)
			return d
		},
	}
	moves := map[string]bool{
		route.StatusBacklog: true, route.StatusQueued: true, route.StatusWaitingOnYou: true,
		route.StatusReview: true, route.StatusReadyToMerge: true, route.StatusRunning: false,
	}
	for how, dec := range decide {
		for status, want := range moves {
			t.Run(how+" on "+status, func(t *testing.T) {
				d := dec(t, rowStatus(status))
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
}
