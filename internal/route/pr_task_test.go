package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestPRFollowUpTakesTheLinkedTasksAgent: a follow-up's variant is its
// linked task's agent, then its project's default agent, then the
// default variant; the pull request's `kelos:<variant>` labels pick
// nothing, two of them included.
func TestPRFollowUpTakesTheLinkedTasksAgent(t *testing.T) {
	r := router()
	labelled := openPR("kelos:deepseek", "kelos:gpt-sol")
	byHand := handPR("kelos:deepseek")
	cases := []struct {
		name string
		pr   *event.PullRequest
		task route.PRTask
		want string
		run  string
	}{
		{"task agent", labelled, route.PRTask{Ref: run.VikunjaRef(5), ID: 5, GordonID: legacyGordonTask, Agent: "claude-sonnet", DefaultAgent: "gpt-sol"}, "claude-sonnet",
			"grdn-7-vigie-followup-4-cmt77"},
		{"row without an agent", labelled, route.PRTask{Ref: run.VikunjaRef(5), ID: 5, GordonID: legacyGordonTask, DefaultAgent: "gpt-sol"}, "gpt-sol", "grdn-7-vigie-followup-4-cmt77"},
		{"no settings", labelled, route.PRTask{Ref: run.VikunjaRef(5), ID: 5, GordonID: legacyGordonTask}, "claude-opus", "grdn-7-vigie-followup-4-cmt77"},
		{"hand PR takes the project default", byHand, route.PRTask{DefaultAgent: "gpt-sol"}, "gpt-sol",
			"notask-vigie-followup-4-cmt77"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go", true))
			task := c.task
			fd := family(t, r.Decide(d, route.State{PullRequest: c.pr, PRTask: &task}, replay.Ledger{}))
			expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != c.run || fd.Runs[0].Identity.Variant != c.want ||
				fd.Runs[0].Profile.Variant != c.want {
				t.Fatalf("runs %+v, want %s as %s", fd.Runs, c.run, c.want)
			}
		})
	}
}

// TestPRFollowUpWaitsForItsLinkedTask: a follow-up whose linked task is
// unread, or was read for another task, retries instead of running as
// the wrong agent.
func TestPRFollowUpWaitsForItsLinkedTask(t *testing.T) {
	r := router()
	d := ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go", true))
	for name, st := range map[string]route.State{
		"unread":       {PullRequest: openPR()},
		"another task": {PullRequest: openPR(), PRTask: &route.PRTask{Ref: run.VikunjaRef(6), ID: 6, Agent: "gpt-sol"}},
		"none for one": {PullRequest: openPR(), PRTask: &route.PRTask{}},
	} {
		t.Run(name, func(t *testing.T) {
			expectFamily(t, family(t, r.Decide(d, st, replay.Ledger{})), run.PRFollowUp, route.Retry, route.ReasonStateUnavailable)
		})
	}
}

// TestAgentPRIsATaskBranch: an agent pull request is an open one by an
// allowed author linked to a task; labels make none.
func TestAgentPRIsATaskBranch(t *testing.T) {
	r := router()
	closed, stranger, zero := openPR(), openPR(), openPR()
	closed.State, stranger.Author, zero.HeadRef = "closed", "mallory", "kelos/vikunja-0"
	for _, c := range []struct {
		name string
		pr   *event.PullRequest
		want bool
	}{
		{"task branch", openPR(), true},
		{"variant-labelled hand PR", handPR("kelos:claude-opus"), false},
		{"closed", closed, false},
		{"stranger", stranger, false},
		{"task zero", zero, false},
	} {
		if got := r.AgentPR(*c.pr); got != c.want {
			t.Errorf("%s: AgentPR = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestReviewRunsWaitForTheLinkedTask: a review run reads the pull
// request's linked task (its labels select the run's cores) and retries
// while it is unread; a skipped review needs none.
func TestReviewRunsWaitForTheLinkedTask(t *testing.T) {
	r := router()
	o := prOpts{action: "synchronize", author: "sperano", head: "kelos/vikunja-5"}
	ev, err := event.Parse(prEvent(t, o))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Reads(ev); !got.PullRequest || !got.Files || got.LinkedTask != "vigie" {
		t.Errorf("review reads %+v, want the PR, its files and its linked task", got)
	}
	fd := family(t, r.Decide(prEvent(t, o), route.State{PullRequest: openPR()}, replay.Ledger{}))
	expectFamily(t, fd, run.PRReview, route.Retry, route.ReasonStateUnavailable)
	onboard := prOpts{action: "synchronize", author: "sperano", head: "onboard/vigie"}
	skipped := family(t, r.Decide(prEvent(t, onboard), route.State{PullRequest: openPR()}, replay.Ledger{}))
	expectFamily(t, skipped, run.PRReview, route.Act, route.ReasonSkipBranch)
}
