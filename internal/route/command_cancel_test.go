package route_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The pull-request runs task 5 leads, live, and one finished.
var (
	liveFollowUp = route.RunRecord{Name: "grdn-5-sillage-fu-r12-c9", Active: true, Exists: true,
		Family: run.PRFollowUp, TaskID: 5}
	liveReview = route.RunRecord{Name: "grdn-5-sillage-12-idiomatic-go-0123abcd", Active: true, Exists: true,
		Family: run.PRReview, TaskID: 5}
	endedConflict = route.RunRecord{Name: "grdn-5-sillage-conflict-12-89abcdef-01", Exists: true,
		Family: run.PRConflict, TaskID: 5}
	// otherReview is a live review another task (6) leads.
	otherReview = route.RunRecord{Name: "grdn-6-sillage-13-idiomatic-go-0123abcd", Active: true, Exists: true,
		Family: run.PRReview, TaskID: 6}
)

// TestCommandCancelStopsPullRequestRuns: a cancel stops the live
// pull-request runs its task leads, never a finished one or another
// task's: in review (or with no agent run live) alone, under the
// pull-request stop notice, the task keeping its status; out of review
// with the task's agent runs, or as it drops a queued start or pauses a
// chain, under the cancel notice, the task back in the backlog. In
// review, an agent run stays live.
func TestCommandCancelStopsPullRequestRuns(t *testing.T) {
	cases := []struct {
		name   string
		labels []string
		led    replay.Ledger
		reason string
		kind   string
		detail string
		status string
	}{
		{"in review", nil, rowStatus(route.StatusReview, liveFollowUp, liveReview, endedConflict, otherReview),
			route.ReasonPRRunsStopped, "pr-runs-stop", liveReview.Name + "," + liveFollowUp.Name, ""},
		{"ready to merge, an agent run left live", nil, rowStatus(route.StatusReadyToMerge, liveRun, liveReview),
			route.ReasonPRRunsStopped, "pr-runs-stop", liveReview.Name, ""},
		{"waiting on the owner, no agent run", nil, rowStatus(route.StatusWaitingOnYou, liveFollowUp),
			route.ReasonPRRunsStopped, "pr-runs-stop", liveFollowUp.Name, ""},
		{"running, with the agent run", nil, rowStatus(route.StatusRunning, liveRun, liveReview), "",
			"cancel-stop", liveRun.Name + "," + liveReview.Name, route.StatusBacklog},
		{"queued, the start dropped with them", nil, rowStatus(route.StatusQueued, liveFollowUp, otherReview),
			route.ReasonBlocked, "cancel-stop", liveFollowUp.Name, route.StatusBacklog},
		{"a chain under way, paused with them", []string{"chain"}, rowStatus(route.StatusRunning, liveReview),
			route.ReasonChainPaused, "cancel-stop", liveReview.Name, route.StatusBacklog},
		{"a chain held for the owner, paused with them", []string{"chain"},
			rowStatus(route.StatusWaitingOnYou, liveFollowUp, endedConflict),
			route.ReasonChainPaused, "cancel-stop", liveFollowUp.Name, route.StatusBacklog},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandCancel},
				route.State{Task: openTask(c.labels, "claude-opus")}, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, c.reason)
			want := []string{"cancel-run:task/5", "post-notice:task/5:" + c.kind + ":" + c.detail}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Fatalf("actions %v, want %v", got, want)
			}
			if fd.Actions[0].Detail != c.detail || fd.Actions[1].Detail != c.detail {
				t.Errorf("details %q, %q; want %q", fd.Actions[0].Detail, fd.Actions[1].Detail, c.detail)
			}
			if fd.Actions[1].After != fd.Actions[0].Key {
				t.Errorf("the notice waits for %q, want the cancellation %q", fd.Actions[1].After, fd.Actions[0].Key)
			}
			got := ""
			if d.StatusChange != nil {
				got = d.StatusChange.Status
				if !reflect.DeepEqual(d.StatusChange.From, route.OpenStatuses) {
					t.Errorf("status from %v, want the open statuses", d.StatusChange.From)
				}
			}
			if got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
		})
	}
}

// TestCommandCancelInReviewWithNothingLive: a finished pull-request run
// or another task's live one leaves a cancel in review refused, pr-open.
func TestCommandCancelInReviewWithNothingLive(t *testing.T) {
	led := rowStatus(route.StatusReview, endedConflict, otherReview)
	d, fd := decideCmd(t, router(), event.Command{Name: event.CommandCancel},
		route.State{Task: openTask(nil, "claude-opus")}, led)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonPROpen)
	if len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Fatalf("actions %v, status %+v; want none", keys(fd.Actions), d.StatusChange)
	}
}
