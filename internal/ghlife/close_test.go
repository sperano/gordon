package ghlife

import (
	"net/http"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
)

func closeAction() action.Action {
	a := action.New(action.ClosePullRequest, action.PullRequest("sperano/vigie", 4), "")
	a.Key += ":k1"
	return a
}

// TestCloseClosesAnOpenPullRequestOnce: the close sets the state closed
// with a pull requests write token, once: the next attempt and Recover
// find it closed.
func TestCloseClosesAnOpenPullRequestOnce(t *testing.T) {
	g := newMergeGitHub(t)
	ex := mergeExecutor(g, nil)
	for range 2 {
		if err := ex.Execute(ctx, closeAction()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []map[string]string{{"state": "closed"}}; len(g.closes) != 1 || !mapsEqual(g.closes[0], want[0]) {
		t.Fatalf("closes %v, want %v once", g.closes, want)
	}
	if !slices.Contains(g.tokens, "vigie:pull_requests=write") {
		t.Errorf("tokens %v: the close needs a pull requests write token", g.tokens)
	}
	if g.merged {
		t.Error("the close merged the pull request")
	}
	if done, err := ex.Recover(ctx, closeAction()); !done || err != nil {
		t.Errorf("Recover after the close = %v, %v", done, err)
	}
}

// TestCloseLeavesAClosedOrMergedPullRequest: nothing is written to a pull
// request closed or merged already.
func TestCloseLeavesAClosedOrMergedPullRequest(t *testing.T) {
	for name, change := range map[string]func(*mergeGitHub){
		"closed": func(g *mergeGitHub) { g.state = "closed" },
		"merged": func(g *mergeGitHub) { g.merged, g.state = true, "closed" },
	} {
		g := newMergeGitHub(t)
		change(g)
		if err := mergeExecutor(g, nil).Execute(ctx, closeAction()); err != nil || len(g.closes) != 0 {
			t.Errorf("%s: %v, closes %v", name, err, g.closes)
		}
	}
}

// TestCloseRecoverSaysOpenUntilClosed: Recover reports an open pull
// request as not closed yet.
func TestCloseRecoverSaysOpenUntilClosed(t *testing.T) {
	if done, err := mergeExecutor(newMergeGitHub(t), nil).Recover(ctx, closeAction()); done || err != nil {
		t.Errorf("Recover of an open pull request = %v, %v; want false, nil", done, err)
	}
}

// TestCloseFailures: a refused close fails permanently, a server error is
// retried, and a target that is no pull request is refused.
func TestCloseFailures(t *testing.T) {
	for _, c := range []struct {
		status    int
		permanent bool
	}{{http.StatusForbidden, true}, {http.StatusBadGateway, false}} {
		g := newMergeGitHub(t)
		g.answer = c.status
		err := mergeExecutor(g, nil).Execute(ctx, closeAction())
		if err == nil || outcome.IsPermanent(err) != c.permanent {
			t.Errorf("HTTP %d: %v, want permanent %v", c.status, err, c.permanent)
		}
	}
	bad := action.New(action.ClosePullRequest, action.Target("github/sperano/vigie/issue/4"), "")
	if err := mergeExecutor(newMergeGitHub(t), nil).Execute(ctx, bad); !outcome.IsPermanent(err) {
		t.Errorf("issue target: %v", err)
	}
}
