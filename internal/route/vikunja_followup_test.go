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
