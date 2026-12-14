package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// reviewedHead is the head a branch update updated from.
const reviewedHead = "feed0123feed0123feed0123feed0123feed0123"

// baseUpdateState is openPR, changing a Go file, as Gordon's branch
// update of reviewedHead, whose check runs are checks.
func baseUpdateState(checks ...event.CheckRun) route.State {
	pr := openPR()
	pr.Files = []string{"cmd/main.go"}
	st := withLinked(route.State{PullRequest: pr})
	st.BaseUpdate = &route.BaseUpdate{From: reviewedHead, Checks: checks}
	return st
}

// TestBaseUpdateCarriesPassedReviews pins a push that only brings in the
// base: when every reviewer the pull request expects passed on the head
// it updated, no reviewer starts and each one's check is posted skipped,
// naming that head; the latest run of a name counts.
func TestBaseUpdateCarriesPassedReviews(t *testing.T) {
	o := prOpts{action: "synchronize", author: "sperano", head: "feature"}
	st := baseUpdateState(check(1, "review/pr-challenger", "completed", "failure", readAt),
		check(2, "review/pr-challenger", "completed", "success", readAt),
		check(3, "review/idiomatic-go", "completed", "neutral", readAt))
	fd := family(t, router().Decide(prEvent(t, o), st, replay.Ledger{}))
	expectFamily(t, fd, run.PRReview, route.Act, route.ReasonBaseUpdate)
	want := []string{"post-skipped-checks:github/sperano/vigie/pull/4:review/pr-challenger@abc12345",
		"post-skipped-checks:github/sperano/vigie/pull/4:review/idiomatic-go@abc12345"}
	if got := keys(fd.Actions); !slices.Equal(got, want) || len(fd.Runs) != 0 {
		t.Fatalf("actions %v runs %v, want %v and no run", got, fd.Runs, want)
	}
	for _, a := range fd.Actions {
		if a.Detail != route.SkipByBase+reviewedHead {
			t.Errorf("%s detail %q, want the reviewed head", a.Key, a.Detail)
		}
	}
}

// TestBaseUpdateReviewedWhenAReviewDidNotPass: a reviewer's check failed,
// unfinished or missing on the updated head starts the reviews as any
// push does.
func TestBaseUpdateReviewedWhenAReviewDidNotPass(t *testing.T) {
	o := prOpts{action: "synchronize", author: "sperano", head: "feature"}
	passed := check(1, "review/pr-challenger", "completed", "success", readAt)
	cases := map[string]route.State{
		"failed":     baseUpdateState(passed, check(2, "review/idiomatic-go", "completed", "failure", readAt)),
		"unfinished": baseUpdateState(passed, check(2, "review/idiomatic-go", "in_progress", "", readAt)),
		"missing":    baseUpdateState(passed),
	}
	for name, st := range cases {
		t.Run(name, func(t *testing.T) {
			fd := family(t, router().Decide(prEvent(t, o), st, replay.Ledger{}))
			if fd.Outcome != route.Dispatch || len(fd.Runs) != 2 {
				t.Errorf("outcome %s runs %v, want both reviewers dispatched", fd.Outcome, fd.Runs)
			}
		})
	}
}

// TestBaseUpdateReadOnlyOnSynchronize: only a push reads whether its head
// is a branch update.
func TestBaseUpdateReadOnlyOnSynchronize(t *testing.T) {
	r := router()
	for action, want := range map[string]bool{"synchronize": true, "opened": false, "ready_for_review": false} {
		e, err := event.Parse(prEvent(t, prOpts{action: action, author: "sperano", head: "feature"}))
		if err != nil {
			t.Fatal(err)
		}
		got := r.Reads(e)
		if got.BaseUpdate != want {
			t.Errorf("%s: BaseUpdate read %v, want %v", action, got.BaseUpdate, want)
		}
	}
}
