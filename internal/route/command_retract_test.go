package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// queuedFollowUp is task 5's follow-up of comment, waiting for its Task.
func queuedFollowUp(name string, family run.Family, comment int64) route.RunRecord {
	return route.RunRecord{Name: name, Active: true, Family: family, TaskID: 5, Comment: comment}
}

func TestCommandRetract(t *testing.T) {
	first := queuedFollowUp("vik-5-sillage-followup-cmt9001", run.VikunjaFollowUp, 9001)
	second := queuedFollowUp("vik-5-sillage-followup-cmt9002", run.VikunjaFollowUpAnswer, 9002)
	discuss := queuedFollowUp("vik-5-sillage-followup-cmt9003", run.VikunjaFollowUpDiscuss, 9003)
	started := route.RunRecord{Name: "vik-5-sillage-followup-cmt9004", Active: true, Exists: true,
		Family: run.VikunjaFollowUp, TaskID: 5, Comment: 9004}
	answered := route.RunRecord{Name: "vik-5-sillage-followup-cmt9005", Family: run.VikunjaFollowUp, TaskID: 5, Comment: 9005}
	queuedImpl := route.RunRecord{Name: "vik-5-sillage-impl-opus", Active: true, Family: run.VikunjaImplement, TaskID: 5}
	cases := []struct {
		name    string
		comment int64
		runs    []route.RunRecord
		outcome route.Outcome
		reason  string
		detail  string
		status  string
	}{
		{"every queued message behind a live run", 0, []route.RunRecord{liveRun, first, second, discuss}, route.Act, "",
			first.Name + "," + second.Name + "," + discuss.Name, ""},
		{"the message named", 9002, []route.RunRecord{liveRun, first, second}, route.Act, "", second.Name, ""},
		{"the last queued message of an idle task", 0, []route.RunRecord{first, answered}, route.Act, "", first.Name,
			route.StatusWaitingOnYou},
		{"another queued message keeps the task running", 9001, []route.RunRecord{first, second}, route.Act, "",
			first.Name, ""},
		{"a queued start is no message", 0, []route.RunRecord{queuedImpl, first}, route.Act, "", first.Name, ""},
		{"a started follow-up is answering", 0, []route.RunRecord{started}, route.Ignore, route.ReasonNothingQueued, "", ""},
		{"an answered follow-up is no longer queued", 0, []route.RunRecord{answered}, route.Ignore,
			route.ReasonNothingQueued, "", ""},
		{"a message not queued", 9009, []route.RunRecord{liveRun, first}, route.Ignore, route.ReasonNothingQueued, "", ""},
		{"nothing at all", 0, nil, route.Ignore, route.ReasonNothingQueued, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := rowStatus(route.StatusRunning, c.runs...)
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandRetract, Comment: c.comment},
				route.State{Task: inBucket("Doing", nil, "claude-opus")}, led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			var want []string
			if c.detail != "" {
				want = []string{"retract-run:vikunja/task/5"}
			}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			if c.detail != "" && fd.Actions[0].Detail != c.detail {
				t.Errorf("retracts %q, want %q", fd.Actions[0].Detail, c.detail)
			}
			got := ""
			if d.StatusChange != nil {
				got = d.StatusChange.Status
				if !slices.Equal(d.StatusChange.From, []string{route.StatusRunning}) {
					t.Errorf("status from %v, want running only", d.StatusChange.From)
				}
			}
			if got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
		})
	}
}

func TestOneWordCommentRetracts(t *testing.T) {
	queued := queuedFollowUp("vik-5-sillage-followup-cmt9001", run.VikunjaFollowUp, 9001)
	st := route.State{Task: inBucket("Doing", nil, "claude-opus")}
	d := router().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon retract</p>", "eric"), st,
		replay.Ledger{Runs: []route.RunRecord{liveRun, queued}})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []string{"react:vikunja/comment/9:eyes", "retract-run:vikunja/task/5"}
	if got := keys(fd.Actions); !slices.Equal(got, want) || fd.Actions[1].Detail != queued.Name {
		t.Errorf("actions %v (%q), want %v of %s", got, fd.Actions[1].Detail, want, queued.Name)
	}
}
