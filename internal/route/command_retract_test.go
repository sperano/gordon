package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// queuedFollowUp is task 5's follow-up of Gordon message message,
// waiting for its Task.
func queuedFollowUp(name string, family run.Family, message int64) route.RunRecord {
	return route.RunRecord{Name: name, Active: true, Family: family, TaskID: 5, Message: message}
}

func TestCommandRetract(t *testing.T) {
	first := queuedFollowUp("grdn-5-sillage-followup-msg9001", run.TaskFollowUp, 9001)
	second := queuedFollowUp("grdn-5-sillage-followup-msg9002", run.TaskFollowUpAnswer, 9002)
	discuss := queuedFollowUp("grdn-5-sillage-followup-msg9003", run.TaskFollowUpDiscuss, 9003)
	started := route.RunRecord{Name: "grdn-5-sillage-followup-msg9004", Active: true, Exists: true,
		Family: run.TaskFollowUp, TaskID: 5, Message: 9004}
	answered := route.RunRecord{Name: "grdn-5-sillage-followup-msg9005", Family: run.TaskFollowUp, TaskID: 5, Message: 9005}
	queuedImpl := route.RunRecord{Name: "grdn-5-sillage-impl-opus", Active: true, Family: run.TaskImplement, TaskID: 5}
	cases := []struct {
		name    string
		message int64
		runs    []route.RunRecord
		outcome route.Outcome
		reason  string
		detail  string
	}{
		{"every queued message behind a live run", 0, []route.RunRecord{liveRun, first, second, discuss}, route.Act, "",
			first.Name + "," + second.Name + "," + discuss.Name},
		{"the message named", 9002, []route.RunRecord{liveRun, first, second}, route.Act, "", second.Name},
		{"the last queued message of an idle task", 0, []route.RunRecord{first, answered}, route.Act, "", first.Name},
		{"one of several queued messages", 9001, []route.RunRecord{first, second}, route.Act, "", first.Name},
		{"a queued start is no message", 0, []route.RunRecord{queuedImpl, first}, route.Act, "", first.Name},
		{"a started follow-up is answering", 0, []route.RunRecord{started}, route.Ignore, route.ReasonNothingQueued, ""},
		{"an answered follow-up is no longer queued", 0, []route.RunRecord{answered}, route.Ignore,
			route.ReasonNothingQueued, ""},
		{"a message not queued", 9009, []route.RunRecord{liveRun, first}, route.Ignore, route.ReasonNothingQueued, ""},
		{"nothing at all", 0, nil, route.Ignore, route.ReasonNothingQueued, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := rowStatus(route.StatusRunning, c.runs...)
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandRetract, Message: c.message},
				route.State{Task: openTask(nil, "claude-opus")}, led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			var want []string
			if c.detail != "" {
				want = []string{"retract-run:task/5"}
			}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			if c.detail != "" && fd.Actions[0].Detail != c.detail {
				t.Errorf("retracts %q, want %q", fd.Actions[0].Detail, c.detail)
			}
			// The retraction moves the status, from what it left
			// (submit.Retractor), never the router from its earlier view.
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none", *d.StatusChange)
			}
		})
	}
}
