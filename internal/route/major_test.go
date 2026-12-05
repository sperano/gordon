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
	majorRepo = "sperano/hollingsworth"
	renovate  = "renovate[bot]"
	majorSHA  = "6d1f3a2b4c5e6f708192a3b4c5d6e7f8091a2b3c"
	// majorBody lists two major updates and a minor one.
	majorBody = "| Package | Type | Update | Change |\n|---|---|---|---|\n" +
		"| [argo-cd](https://x) | | major | `8.6.4` → `9.0.0` |\n" +
		"| [cert-manager](https://x) | | minor | `1.20.0` → `1.21.0` |\n" +
		"| [valkey](https://x) | | major | `2.4.0` → `3.0.1` |\n"
)

func majorDelivery(t *testing.T, action, author, repository string, labels ...string) event.Delivery {
	t.Helper()
	ls := []map[string]any{}
	for _, l := range labels {
		ls = append(ls, map[string]any{"name": l})
	}
	return ghDelivery(t, "pull_request", map[string]any{"action": action, "_repo": repository,
		"sender": map[string]any{"login": author},
		"pull_request": map[string]any{"number": 12, "state": "open", "user": map[string]any{"login": author},
			"head": map[string]any{"ref": "renovate/major-argo-cd", "sha": majorSHA, "repo": map[string]any{"full_name": repository}},
			"base": map[string]any{"ref": "main"}, "labels": ls}})
}

func freshMajor() *event.PullRequest {
	return &event.PullRequest{Repository: majorRepo, Number: 12, State: "open", Author: renovate,
		HeadRef: "renovate/major-argo-cd", HeadSHA: majorSHA, HeadRepo: majorRepo, Labels: []string{"major"}, Body: majorBody}
}

// TestMajorReads: only a delivery the rule may act on reads the pull
// request, without its files unless it may also review.
func TestMajorReads(t *testing.T) {
	r := router()
	cases := []struct {
		name                   string
		d                      event.Delivery
		pullRequest, withFiles bool
	}{
		{"labeled", majorDelivery(t, "labeled", renovate, majorRepo, "major"), true, false},
		{"edited", majorDelivery(t, "edited", renovate, majorRepo, "major"), true, false},
		{"reopened", majorDelivery(t, "reopened", renovate, majorRepo, "major"), true, false},
		{"opened reviews too", majorDelivery(t, "opened", renovate, majorRepo, "major"), true, true},
		{"synchronize reviews only", majorDelivery(t, "synchronize", renovate, majorRepo, "major"), true, true},
		{"unlabeled", majorDelivery(t, "unlabeled", renovate, majorRepo, "major"), false, false},
		{"other author", majorDelivery(t, "labeled", "sperano", majorRepo, "major"), false, false},
		{"no label", majorDelivery(t, "labeled", renovate, majorRepo, "dependencies"), false, false},
		{"no rule", majorDelivery(t, "labeled", renovate, "sperano/lucarne", "major"), false, false},
	}
	for _, c := range cases {
		ev, err := event.Parse(c.d)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Reads(ev); got.PullRequest != c.pullRequest || got.Files != c.withFiles {
			t.Errorf("%s: reads %+v, want pull request %v files %v", c.name, got, c.pullRequest, c.withFiles)
		}
	}
}

// TestMajorTaskOneActionPerMajorUpdate: each major row is its own
// action, keyed on the pull request and the package's target major.
func TestMajorTaskOneActionPerMajorUpdate(t *testing.T) {
	dec := router().DecideAuthenticated(majorDelivery(t, "edited", renovate, majorRepo, "major"),
		route.State{PullRequest: freshMajor()}, replay.Ledger{})
	fd := family(t, dec)
	expectFamily(t, fd, run.RenovateMajorTask, route.Act, "")
	want := []string{"create-major-task:vikunja/project/3:sperano/hollingsworth:12:argo-cd@9",
		"create-major-task:vikunja/project/3:sperano/hollingsworth:12:valkey@3"}
	if got := keys(fd.Actions); !slices.Equal(got, want) || fd.Project != "hollingsworth" {
		t.Errorf("actions %v in %q, want %v in hollingsworth", got, fd.Project, want)
	}
}

// TestMajorTaskDecidesOnTheFreshPullRequest: the delivery only says
// whether to look; the fresh author, label, state and body decide.
func TestMajorTaskDecidesOnTheFreshPullRequest(t *testing.T) {
	cases := []struct {
		name    string
		edit    func(*event.PullRequest)
		outcome route.Outcome
		reason  string
	}{
		{"author changed", func(p *event.PullRequest) { p.Author = "sperano" }, route.Ignore, route.ReasonMajorNotRenovate},
		{"label removed", func(p *event.PullRequest) { p.Labels = []string{"dependencies"} }, route.Ignore, route.ReasonMajorNoLabel},
		{"closed", func(p *event.PullRequest) { p.State = "closed" }, route.Stale, route.ReasonPullRequestClosed},
		{"no table", func(p *event.PullRequest) { p.Body = "Renovate retired this PR." }, route.Ignore, route.ReasonMajorNoUpdate},
	}
	for _, c := range cases {
		pr := freshMajor()
		c.edit(pr)
		dec := router().DecideAuthenticated(majorDelivery(t, "labeled", renovate, majorRepo, "major"),
			route.State{PullRequest: pr}, replay.Ledger{})
		fd := family(t, dec)
		expectFamily(t, fd, run.RenovateMajorTask, c.outcome, c.reason)
		if len(fd.Actions) != 0 {
			t.Errorf("%s: actions %v, want none", c.name, keys(fd.Actions))
		}
	}
}

// TestMajorTaskRetriesUnreadState: a pull request that could not be read
// is retried, not decided.
func TestMajorTaskRetriesUnreadState(t *testing.T) {
	dec := router().DecideAuthenticated(majorDelivery(t, "labeled", renovate, majorRepo, "major"), route.State{}, replay.Ledger{})
	expect(t, dec, route.Retry, route.ReasonStateUnavailable)
}

// TestMajorTaskOff: an empty rule list leaves a Renovate major pull
// request's labeled delivery unrouted.
func TestMajorTaskOff(t *testing.T) {
	r := router()
	r.Config.MajorTasks = nil
	dec := r.DecideAuthenticated(majorDelivery(t, "labeled", renovate, majorRepo, "major"),
		route.State{PullRequest: freshMajor()}, replay.Ledger{})
	expect(t, dec, route.Ignore, route.ReasonActionNotRouted)
}
