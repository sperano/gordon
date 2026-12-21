package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	conflictBase = "89abcdef0123456789"
	conflictHead = "abc12345"
)

// conflictEvent is the conflict reconciliation's delivery of a conflict
// on vigie's PR 4, synthetic unless webhook.
func conflictEvent(t *testing.T, workspace string, webhook bool) event.Delivery {
	t.Helper()
	return conflictEventOn(t, workspace, "kelos/task-5", webhook)
}

// conflictEventOn is conflictEvent on a pull request whose head is head.
func conflictEventOn(t *testing.T, workspace, head string, webhook bool) event.Delivery {
	t.Helper()
	d := ghDelivery(t, "pull_request", map[string]any{"action": event.ActionConflict, "sender": map[string]any{"login": "sperano"},
		"gordon": map[string]any{"workspace": workspace},
		"pull_request": map[string]any{"number": 4, "state": "open", "user": map[string]any{"login": "sperano"},
			"base": map[string]any{"ref": "main", "sha": conflictBase},
			"head": map[string]any{"ref": head, "sha": conflictHead, "repo": map[string]any{"full_name": repo}}}})
	if !webhook {
		d.Headers[event.SyntheticHeader] = "reconcile"
	}
	return d
}

// conflictedPR is the fresh PR in conflict, with labels.
func conflictedPR(labels ...string) *event.PullRequest {
	pr := openPR(labels...)
	no := false
	pr.BaseRef, pr.BaseSHA, pr.Mergeable, pr.MergeableState = "main", conflictBase, &no, event.MergeableDirty
	return pr
}

// conflictState is the fresh conflicted pr, linked to task 5 whose row
// names agent.
func conflictState(pr *event.PullRequest, agent string) route.State {
	return route.State{PullRequest: pr, PRTask: &route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: agent}}
}

func TestEpisodeIsTheLegacyID(t *testing.T) {
	// reconcile_conflicts.conflict_payload's id for these inputs.
	got := route.Episode("sperano/gordon", "gordon", "claude-opus", 7, "89abcdef0123456789abcdef", "0123456789abcdef")
	if got != "1309fa22-7-89abcdef-01234567" {
		t.Errorf("Episode = %q", got)
	}
	if got := route.Episode("r", "w", "v", 1, "ab", "cd"); got != "1b81654c-1-ab-cd" {
		t.Errorf("short SHAs: %q", got)
	}
}

func TestConflictDispatch(t *testing.T) {
	r := router()
	// The PR's labels name another variant: the linked task's agent wins.
	dec := r.DecideAuthenticated(conflictEvent(t, "vigie", false), conflictState(conflictedPR("kelos:deepseek"), "gpt-sol"),
		replay.Ledger{})
	fd := family(t, dec)
	expectFamily(t, fd, run.PRConflict, route.Dispatch, "")
	name := "grdn-5-vigie-conflict-4-89abcdef-abc12345"
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v", fd.Runs)
	}
	rn := fd.Runs[0]
	if rn.Name != name || rn.Branch != "kelos/task-5" || rn.Identity.Variant != "gpt-sol" || rn.Identity.Workspace != "vigie" ||
		rn.Identity.Project != "vigie" || rn.Profile.Mode != "followup" {
		t.Errorf("run %+v", rn)
	}
	// The submission, then the conflict-started notice on the pull
	// request once the run is submitted.
	want := []string{"submit-task:kelos/kelos-agents/" + name,
		"post-notice:github/sperano/vigie/pull/4:conflict-started:" + name}
	if !slices.Equal(keys(fd.Actions), want) || fd.Actions[1].After != fd.Actions[0].Key {
		t.Errorf("actions %v, want %v, the notice after the submission", keys(fd.Actions), want)
	}
	if dec.RequestKey != "github/sperano/vigie/pull/4/gordon-conflict/"+conflictHead {
		t.Errorf("request key %q", dec.RequestKey)
	}
}

func TestConflictGates(t *testing.T) {
	r := router()
	byStranger, fork, closed, drafted, moved, rebased := conflictedPR(), conflictedPR(),
		conflictedPR(), conflictedPR(), conflictedPR(), conflictedPR()
	byStranger.Author, fork.HeadRepo, closed.State, drafted.Draft = "mallory", "fork/vigie", "closed", true
	moved.HeadSHA, rebased.BaseSHA = "fedcba98", "0000000000"
	unknown, clean, behind := conflictedPR(), conflictedPR(), conflictedPR()
	yes := true
	unknown.Mergeable, clean.Mergeable, clean.MergeableState, behind.MergeableState = nil, &yes, "clean", "behind"
	retargeted, byHand := conflictedPR(), conflictedPR("kelos:gpt-sol")
	retargeted.BaseRef, byHand.HeadRef = "feature", "fix-typo"
	cases := []struct {
		name    string
		d       event.Delivery
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		{"stranger", conflictEvent(t, "vigie", false), conflictState(byStranger, "gpt-sol"), route.Reject, route.ReasonAuthorNotAllowed},
		{"fork", conflictEvent(t, "vigie", false), conflictState(fork, "gpt-sol"), route.Ignore, route.ReasonForeignHead},
		{"closed since", conflictEvent(t, "vigie", false), conflictState(closed, "gpt-sol"), route.Stale, route.ReasonPullRequestClosed},
		{"drafted since", conflictEvent(t, "vigie", false), conflictState(drafted, "gpt-sol"), route.Stale, route.ReasonDraft},
		{"head moved", conflictEvent(t, "vigie", false), conflictState(moved, "gpt-sol"), route.Stale, route.ReasonEpisodeMoved},
		{"base moved", conflictEvent(t, "vigie", false), conflictState(rebased, "gpt-sol"), route.Stale, route.ReasonEpisodeMoved},
		{"base ref changed", conflictEvent(t, "vigie", false), conflictState(retargeted, "gpt-sol"), route.Stale, route.ReasonEpisodeMoved},
		{"mergeability unknown", conflictEvent(t, "vigie", false), conflictState(unknown, "gpt-sol"), route.Retry, route.ReasonMergeabilityUnknown},
		{"mergeable", conflictEvent(t, "vigie", false), conflictState(clean, "gpt-sol"), route.Stale, route.ReasonNoConflict},
		{"not dirty", conflictEvent(t, "vigie", false), conflictState(behind, "gpt-sol"), route.Stale, route.ReasonNoConflict},
		{"no linked task", conflictEvent(t, "vigie", false), route.State{PullRequest: byHand, PRTask: &route.PRTask{}},
			route.Ignore, route.ReasonNoLinkedTask},
		{"linked task unread", conflictEvent(t, "vigie", false), route.State{PullRequest: conflictedPR()},
			route.Retry, route.ReasonStateUnavailable},
		{"another task read", conflictEvent(t, "vigie", false), route.State{PullRequest: conflictedPR(), PRTask: &route.PRTask{Ref: run.GordonRef(6), Row: true}},
			route.Retry, route.ReasonStateUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := family(t, r.DecideAuthenticated(c.d, c.st, replay.Ledger{}))
			expectFamily(t, fd, run.PRConflict, c.outcome, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Errorf("runs %v actions %v", fd.Runs, keys(fd.Actions))
			}
		})
	}
}

func TestConflictRefusedBeforeTheState(t *testing.T) {
	r := router()
	// A webhook never carries the action: GitHub sends none such.
	expect(t, r.DecideAuthenticated(conflictEvent(t, "vigie", true), conflictState(conflictedPR(), "gpt-sol"),
		replay.Ledger{}), route.Ignore, route.ReasonActionNotRouted)
	expect(t, r.DecideAuthenticated(conflictEvent(t, "elsewhere", false), conflictState(conflictedPR(), "gpt-sol"),
		replay.Ledger{}), route.Ignore, route.ReasonWorkspaceNotConfigured)
	expect(t, r.DecideAuthenticated(conflictEvent(t, "vigie", false), route.State{}, replay.Ledger{}),
		route.Retry, route.ReasonStateUnavailable)
	if got := r.Reads(mustParse(t, conflictEvent(t, "vigie", false))); !got.PullRequest || got.Files || got.Task != 0 ||
		got.LinkedTask != "vigie" {
		t.Errorf("synthetic conflict reads %+v, want the PR and its linked task", got)
	}
	if got := r.Reads(mustParse(t, conflictEvent(t, "vigie", true))); got.PullRequest || got.LinkedTask != "" {
		t.Errorf("webhook conflict reads %+v, want nothing", got)
	}
	if got := r.Reads(mustParse(t, conflictEvent(t, "elsewhere", false))); got.PullRequest || got.LinkedTask != "" {
		t.Errorf("unconfigured Workspace reads %+v, want nothing", got)
	}
}

func TestConflictRunDeduplicates(t *testing.T) {
	r := router()
	name := "grdn-5-vigie-conflict-4-89abcdef-abc12345"
	st := conflictState(conflictedPR("kelos:follow-up"), "")
	led := replay.Ledger{Runs: []route.RunRecord{{Name: name, Exists: true}}}
	dup := family(t, r.DecideAuthenticated(conflictEvent(t, "vigie", false), st, led))
	expectFamily(t, dup, run.PRConflict, route.Duplicate, route.ReasonRunExists)
	if len(dup.Actions) != 0 {
		t.Errorf("duplicate actions %v, want none: no second conflict-started notice", keys(dup.Actions))
	}
	// Gone and finished: the conflict that lasts runs again, as legacy's
	// name was free again after its TTL.
	led.Runs[0].Exists = false
	expectFamily(t, family(t, r.DecideAuthenticated(conflictEvent(t, "vigie", false), st, led)), run.PRConflict, route.Dispatch, "")
}

func TestConflictVariant(t *testing.T) {
	r := router()
	linked := event.PullRequest{HeadRef: "kelos/task-5", Labels: []string{"kelos:deepseek"}}
	byHand := event.PullRequest{HeadRef: "fix-typo", Labels: []string{"kelos:gpt-sol"}}
	cases := []struct {
		name string
		pr   event.PullRequest
		task route.PRTask
		want string
		ok   bool
	}{
		{"task agent", linked, route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "gpt-sol", DefaultAgent: "claude-sonnet"}, "gpt-sol", true},
		{"project default", linked, route.PRTask{Ref: run.GordonRef(5), Row: true, DefaultAgent: "claude-sonnet"}, "claude-sonnet", true},
		{"unknown agent", linked, route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "retired", DefaultAgent: "claude-sonnet"}, "claude-sonnet", true},
		{"default variant", linked, route.PRTask{Ref: run.GordonRef(5), Row: true}, "claude-opus", true},
		{"no linked task", byHand, route.PRTask{DefaultAgent: "gpt-sol"}, "", false},
		{"task zero", event.PullRequest{HeadRef: "kelos/task-0"}, route.PRTask{}, "", false},
	}
	for _, c := range cases {
		got, ok := r.ConflictVariant(c.pr, c.task)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func mustParse(t *testing.T, d event.Delivery) event.Event {
	t.Helper()
	ev, err := event.Parse(d)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}
