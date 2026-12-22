package ghlife

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// updateAction is pull request 4's branch update after PR 9 merged.
func updateAction() action.Action { return action.BranchUpdate("sperano/vigie", 4, prHead, 9) }

// TestBranchUpdateOutcomes pins the update: a head behind its base is
// updated by GitHub's update-branch pinned to the head (updated), one
// not behind is current with no write, a 422 on an unmoved head is a
// conflict, any other refusal is refused; each is recorded with the head
// it updated from.
func TestBranchUpdateOutcomes(t *testing.T) {
	cases := []struct {
		name   string
		behind int
		status int
		want   string
		put    bool
	}{
		{"behind", 3, 0, route.UpdateUpdated, true},
		{"current", 0, 0, route.UpdateCurrent, false},
		{"conflict", 1, http.StatusUnprocessableEntity, route.UpdateConflict, true},
		{"refused", 1, http.StatusForbidden, route.UpdateRefused, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, l := newFakeGit(t), &fakeSiblingMerges{}
			f.behindBy, f.status["update-branch"] = c.behind, c.status
			if err := siblingExecutor(f, l).Execute(context.Background(), updateAction()); err != nil {
				t.Fatal(err)
			}
			put := slices.Contains(f.called(), "PUT /repos/sperano/vigie/pulls/4/update-branch")
			if put != c.put || c.put && f.bodies["update-branch"]["expected_head_sha"] != prHead {
				t.Errorf("calls %v body %v, want update-branch %v pinned to the head", f.called(), f.bodies["update-branch"], c.put)
			}
			if len(l.updates) != 1 || l.updates[0].Result != c.want || l.updates[0].Sibling != 9 ||
				l.updates[0].PR.HeadSHA != prHead || l.updates[0].PR.HeadRef != "kelos/task-5" {
				t.Errorf("recorded %+v, want %s from the head", l.updates, c.want)
			}
		})
	}
}

// TestBranchUpdateComparesWithTheBaseBranch: the head is compared with
// its pull request's base branch, a slash in its name kept a path.
func TestBranchUpdateComparesWithTheBaseBranch(t *testing.T) {
	f := newFakeGit(t)
	f.baseRef = "release/v 2"
	if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), updateAction()); err != nil {
		t.Fatal(err)
	}
	want := "GET /repos/sperano/vigie/compare/release/v%202..." + prHead
	if !slices.Contains(f.called(), want) {
		t.Errorf("calls %v, want %s", f.called(), want)
	}
}

// TestBranchUpdateHeadMovedOnRefusal: a 422 whose re-read finds the head
// moved records nothing: the new head's own decision follows.
func TestBranchUpdateHeadMovedOnRefusal(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.behindBy, f.status["update-branch"], f.headAfter = 1, http.StatusUnprocessableEntity, sibHead
	if err := siblingExecutor(f, l).Execute(context.Background(), updateAction()); err != nil || len(l.updates) != 0 {
		t.Errorf("err %v recorded %+v, want nothing", err, l.updates)
	}
}

// TestBranchUpdateAmbiguous: an update-branch answered with a 5xx may
// have applied: ambiguous, nothing recorded; its recovery finds the head
// moved and makes no second write.
func TestBranchUpdateAmbiguous(t *testing.T) {
	f, l := newFakeGit(t), &fakeSiblingMerges{}
	f.behindBy, f.status["update-branch"] = 1, http.StatusBadGateway
	ex := siblingExecutor(f, l)
	if err := ex.Execute(context.Background(), updateAction()); !outcome.IsAmbiguous(err) || len(l.updates) != 0 {
		t.Fatalf("err %v recorded %+v", err, l.updates)
	}
	f.head = sibHead
	if done, err := ex.Recover(context.Background(), updateAction()); err != nil || !done {
		t.Errorf("recover %v, %v; want applied", done, err)
	}
}

// TestBranchUpdateApplied: an update recorded after this sibling, or a
// pull request closed, writes nothing.
func TestBranchUpdateApplied(t *testing.T) {
	rec := store.BranchUpdateRecord{Sibling: 9, Result: route.UpdateCurrent}
	rec.PR.Repository, rec.PR.Number, rec.PR.HeadSHA = "sperano/vigie", 4, sibHead
	f := newFakeGit(t)
	if err := siblingExecutor(f, &fakeSiblingMerges{updates: []store.BranchUpdateRecord{rec}}).Execute(context.Background(),
		updateAction()); err != nil || len(f.called()) != 0 {
		t.Errorf("recorded: err %v calls %v, want none", err, f.called())
	}
	f = newFakeGit(t)
	f.state = "closed"
	if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), updateAction()); err != nil ||
		slices.ContainsFunc(f.called(), func(c string) bool { return !strings.HasPrefix(c, "GET ") }) {
		t.Errorf("closed: err %v calls %v, want no write", err, f.called())
	}
}

// TestBranchUpdateRefusesABadAction: a detail naming no pull request, a
// sibling number that is not positive and a head that is not a SHA are
// refused for good, writing nothing.
func TestBranchUpdateRefusesABadAction(t *testing.T) {
	cases := map[string]func(*action.Action){
		"not a number":     func(a *action.Action) { a.Detail = "x" },
		"sibling zero":     func(a *action.Action) { a.Detail = "0" },
		"sibling negative": func(a *action.Action) { a.Detail = "-9" },
		"head":             func(a *action.Action) { a.Value = "notasha" },
	}
	for name, spoil := range cases {
		f := newFakeGit(t)
		bad := updateAction()
		spoil(&bad)
		if err := siblingExecutor(f, &fakeSiblingMerges{}).Execute(context.Background(), bad); !outcome.IsPermanent(err) ||
			len(f.called()) != 0 {
			t.Errorf("%s: %v, calls %v; want permanent and no call", name, err, f.called())
		}
	}
}

// TestBranchUpdateRefusesABadBaseBranch: a pull request whose base
// branch is empty or holds ".." is refused for good, with no comparison
// and no update.
func TestBranchUpdateRefusesABadBaseBranch(t *testing.T) {
	for _, base := range []string{"", "a..b"} {
		f, l := newFakeGit(t), &fakeSiblingMerges{}
		f.baseRef = base
		err := siblingExecutor(f, l).Execute(context.Background(), updateAction())
		if !outcome.IsPermanent(err) || slices.ContainsFunc(f.called(), func(c string) bool { return !strings.HasPrefix(c, "GET /repos/sperano/vigie/pulls/") }) ||
			len(l.updates) != 0 {
			t.Errorf("%q: err %v calls %v recorded %+v; want permanent, no compare or update", base, err, f.called(), l.updates)
		}
	}
}

// fakeBounds answers the conflict runs in flight and the stored budgets.
type fakeBounds struct {
	inFlight int
	limits   []store.GitHubRateLimit
	err      error
}

func (b fakeBounds) RunsInFlight(_ context.Context, family, prefix string) (int, error) {
	if family != "pr-conflict" || prefix != conflictDeliveryPrefix {
		return 0, errors.New("unexpected count")
	}
	return b.inFlight, b.err
}

func (b fakeBounds) GitHubRateLimits(context.Context) ([]store.GitHubRateLimit, error) {
	return b.limits, b.err
}

// TestSiblingWritesShareTheConflictBounds pins the shared bounds: a
// trial merge or branch update is deferred, writing nothing, while the
// conflict runs in flight fill their cap or the core budget is below its
// floor before its reset; a budget whose reset passed holds nothing.
func TestSiblingWritesShareTheConflictBounds(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	low := []store.GitHubRateLimit{{Resource: "core", Remaining: 10, ResetsAt: now.Add(time.Minute)}}
	reset := []store.GitHubRateLimit{{Resource: "core", Remaining: 10, ResetsAt: now.Add(-time.Minute)}}
	cases := []struct {
		name  string
		b     fakeBounds
		limit string
	}{
		{"cap", fakeBounds{inFlight: 2}, DeferCap},
		{"floor", fakeBounds{limits: low}, DeferRateFloor},
		{"floor reset", fakeBounds{limits: reset, inFlight: 1}, ""},
	}
	for _, c := range cases {
		for _, a := range []action.Action{trialAction(), updateAction()} {
			f, l := newFakeGit(t), &fakeSiblingMerges{}
			f.behindBy = 1
			ex := siblingExecutor(f, l)
			ex.Bounds = &ConflictBounds{Store: c.b, MaxRuns: 2, RateFloor: 100, Now: func() time.Time { return now }}
			err := ex.Execute(context.Background(), a)
			limit, deferred := outcome.DeferredLimit(err)
			wrote := slices.ContainsFunc(f.called(), func(c string) bool { return !strings.HasPrefix(c, "GET ") })
			if limit != c.limit || deferred != (c.limit != "") || wrote == deferred {
				t.Errorf("%s %s: err %v calls %v, want deferral %q", c.name, a.Kind, err, f.called(), c.limit)
			}
		}
	}
}

// TestBoundsReadFailureRetries: a bound that cannot be read is a plain
// error (retried), not a deferral.
func TestBoundsReadFailureRetries(t *testing.T) {
	b := &ConflictBounds{Store: fakeBounds{err: errors.New("db down")}, MaxRuns: 2, RateFloor: 100}
	if err := b.hold(context.Background()); err == nil || outcome.IsPermanent(err) {
		t.Errorf("hold %v, want a retried error", err)
	} else if _, deferred := outcome.DeferredLimit(err); deferred {
		t.Errorf("hold %v deferred", err)
	}
}
