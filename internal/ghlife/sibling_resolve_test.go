package ghlife

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// speculation is the tests' action of kind: pull request 4's head
// against 9's.
func speculation(kind action.Kind) action.Action {
	return action.Speculation(kind, "sperano/vigie", laterPR, prHead, earlierPR, sibHead)
}

// sideRef is the side branch's ref path, escaped as GitHub's API takes it.
const sideRef = "/repos/sperano/vigie/git/refs/heads/" + "gordon-resolve-4-11111111-9-22222222"

// TestResolveStartsOnTheSideBranch: both heads open, the side branch is
// created at the pull request's head and the resolution recorded with
// the head's branch, so its run is decided.
func TestResolveStartsOnTheSideBranch(t *testing.T) {
	f, l := newFakeRepo(t), newFakeResolutions()
	f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
	if err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingResolve)); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); !slices.Equal(got, []string{"POST /repos/sperano/vigie/git/refs"}) {
		t.Fatalf("writes %v, want the side branch created", got)
	}
	if b := f.bodies["create-ref"]; b["ref"] != "refs/heads/"+side || b["sha"] != prHead {
		t.Errorf("side branch %v, want %s at the head", b, side)
	}
	if len(l.started) != 1 || l.started[0].HeadSHA != prHead || l.started[0].HeadRef != prBranch ||
		l.started[0].Number != laterPR || l.started[0].Repository != "sperano/vigie" {
		t.Errorf("started %+v, want pull request 4's head on its branch", l.started)
	}
	if o, ok := l.outcomes[resKey]; !ok || o != "" {
		t.Errorf("resolution %q recorded %v, want it pending", o, ok)
	}
}

// TestResolveNothingOnceAHeadMoved: a pull request no longer open at the
// head the action names, or a sibling no longer open at its head, starts
// nothing (each new head is decided on its own).
func TestResolveNothingOnceAHeadMoved(t *testing.T) {
	cases := map[string]func(f *fakeRepo){
		"sibling merged": func(*fakeRepo) {},
		"sibling moved": func(f *fakeRepo) {
			f.pulls[earlierPR].state, f.pulls[earlierPR].merged, f.pulls[earlierPR].head = pullOpen, false, sideHead
		},
		"pull request moved": func(f *fakeRepo) { f.pulls[laterPR].head = sideHead },
		"pull request closed": func(f *fakeRepo) {
			f.pulls[laterPR].state = "closed"
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f, l := newFakeRepo(t), newFakeResolutions()
			if name != "sibling merged" {
				f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
			}
			setup(f)
			err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingResolve))
			if err != nil || len(f.wrote()) != 0 || len(l.outcomes) != 0 {
				t.Errorf("err %v writes %v recorded %v, want nothing", err, f.wrote(), l.outcomes)
			}
		})
	}
}

// TestResolveRecordedIsApplied: a resolution recorded is not started
// again, whatever its heads.
func TestResolveRecordedIsApplied(t *testing.T) {
	f, l := newFakeRepo(t), newFakeResolutions()
	f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
	l.outcomes[resKey] = route.ResolveFailed
	ex := resolveExecutor(f, l, new([]string))
	if done, err := ex.Recover(context.Background(), speculation(action.SiblingResolve)); !done || err != nil {
		t.Errorf("applied %v, %v, want done", done, err)
	}
	if len(f.called()) != 0 {
		t.Errorf("calls %v, want none", f.called())
	}
}

// TestResolveRefusedSideBranchFails: GitHub refusing the side branch
// records the resolution failed (never tried again) on the head's
// branch, so its readiness decision follows, and starts no run; a
// server error is retried with nothing recorded.
func TestResolveRefusedSideBranchFails(t *testing.T) {
	for _, c := range []struct {
		status  int
		want    string
		retried bool
		settled []string
	}{{http.StatusForbidden, route.ResolveFailed, false, []string{"failed kelos/vikunja-5"}},
		{http.StatusBadGateway, "", true, nil}} {
		f, l := newFakeRepo(t), newFakeResolutions()
		f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
		f.status["create-ref"] = c.status
		err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingResolve))
		o, recorded := l.outcomes[resKey]
		if (err != nil) != c.retried || o != c.want || recorded == c.retried || len(l.started) != 0 ||
			!slices.Equal(l.settled, c.settled) {
			t.Errorf("status %d: err %v outcome %q recorded %v started %v settled %v", c.status, err, o, recorded,
				l.started, l.settled)
		}
	}
}

// TestResolveSharesTheConflictBounds: a resolution waits (deferred,
// nothing written) while the conflict runs fill their cap.
func TestResolveSharesTheConflictBounds(t *testing.T) {
	f, l := newFakeRepo(t), newFakeResolutions()
	f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
	ex := resolveExecutor(f, l, new([]string))
	ex.Bounds = &ConflictBounds{Store: fakeBounds{inFlight: 2}, MaxRuns: 2}
	err := ex.Execute(context.Background(), speculation(action.SiblingResolve))
	if limit, ok := worker.DeferredLimit(err); !ok || limit != DeferCap || len(f.wrote()) != 0 {
		t.Errorf("err %v writes %v, want deferred at the cap", err, f.wrote())
	}
}

// pendingReplay is the tests' replay setup: the resolution recorded and
// its run succeeded.
func pendingReplay(t *testing.T) (*fakeRepo, *fakeResolutions) {
	f, l := newFakeRepo(t), newFakeResolutions()
	l.outcomes[resKey] = ""
	l.run = store.ResolveRun{Found: true, State: store.RunFinished, Phase: kelos.PhaseSucceeded}
	return f, l
}

// holdsMessage is the holds commit's message for the tests' sibling.
const holdsMessage = "main holds #9 at 22222222\n\nGordon squash-merged #9: this commit records that main holds " +
	"its head, so the merge that follows replays the resolution instead of redoing it."

// TestReplayReplaysTheResolution pins the replay: a commit of the base
// tip's tree recording that the base holds the sibling's head, merged
// into the side branch, then the pull request fast-forwarded to that
// merge and the side branch deleted; replayed, with no kick.
func TestReplayReplaysTheResolution(t *testing.T) {
	f, l := pendingReplay(t)
	var kicks []string
	if err := resolveExecutor(f, l, &kicks).Execute(context.Background(), speculation(action.SiblingReplay)); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /repos/sperano/vigie/git/commits", "POST /repos/sperano/vigie/merges",
		"PATCH /repos/sperano/vigie/git/refs/heads/kelos/vikunja-5", "DELETE " + sideRef}
	if got := f.wrote(); !slices.Equal(got, want) {
		t.Fatalf("writes %v, want %v", got, want)
	}
	c := f.bodies["commit"]
	if c["tree"] != baseTree || !slices.Equal(c["parents"].([]any), []any{baseTip, sibHead}) ||
		c["message"] != holdsMessage {
		t.Errorf("commit %v, want the base tip's tree with the tip and the sibling's head as parents", c)
	}
	m := f.bodies["merge"]
	if m["base"] != side || m["head"] != holdsHead || m["commit_message"] != "Merge branch 'main' into kelos/vikunja-5" {
		t.Errorf("merge %v, want the holds commit merged into the side branch", m)
	}
	if ff := f.bodies["move-ref"]; ff["sha"] != sideMerge || ff["force"] != false {
		t.Errorf("fast-forward %v, want the side branch's merge, not forced", ff)
	}
	if f.pulls[laterPR].head != sideMerge || !slices.Equal(l.settled, []string{"replayed kelos/vikunja-5"}) || kicks != nil {
		t.Errorf("head %s settled %v kicks %v, want replayed with no kick", f.pulls[laterPR].head, l.settled, kicks)
	}
}

// TestReplayWaitsForTheRun: a run still queued or running defers the
// replay (no limit label), writing and settling nothing.
func TestReplayWaitsForTheRun(t *testing.T) {
	for _, run := range []store.ResolveRun{{Queued: true}, {Found: true, State: "active"}} {
		f, l := pendingReplay(t)
		l.run = run
		err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingReplay))
		limit, deferred := worker.DeferredLimit(err)
		if !deferred || limit != "" || !errors.Is(err, errResolving) || len(f.wrote()) != 0 || l.settled != nil {
			t.Errorf("run %+v: err %v writes %v settled %v, want deferred", run, err, f.wrote(), l.settled)
		}
	}
}

// TestReplaySharesTheConflictBounds: a replay waits (deferred at the
// cap, nothing written or settled) while the conflict runs fill their
// cap, even with its run succeeded.
func TestReplaySharesTheConflictBounds(t *testing.T) {
	f, l := pendingReplay(t)
	ex := resolveExecutor(f, l, new([]string))
	ex.Bounds = &ConflictBounds{Store: fakeBounds{inFlight: 2}, MaxRuns: 2}
	err := ex.Execute(context.Background(), speculation(action.SiblingReplay))
	if limit, ok := worker.DeferredLimit(err); !ok || limit != DeferCap || len(f.wrote()) != 0 || l.settled != nil {
		t.Errorf("err %v writes %v settled %v, want deferred at the cap", err, f.wrote(), l.settled)
	}
}

// TestReplayFallsBack pins every fallback: the resolution is settled
// failed or discarded, its side branch deleted, the pull request's
// branch left as it was, and the conflict reconciliation of its base
// kicked.
func TestReplayFallsBack(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeRepo, *fakeResolutions)
		want  string
	}{
		{"run failed", func(_ *fakeRepo, l *fakeResolutions) { l.run.Phase = kelos.PhaseFailed }, route.ResolveFailed},
		{"no run", func(_ *fakeRepo, l *fakeResolutions) { l.run = store.ResolveRun{} }, route.ResolveFailed},
		{"sibling open", func(f *fakeRepo, _ *fakeResolutions) {
			f.pulls[earlierPR].state, f.pulls[earlierPR].merged = pullOpen, false
		}, route.ResolveDiscarded},
		{"sibling merged another head", func(f *fakeRepo, _ *fakeResolutions) { f.pulls[earlierPR].head = sideHead }, route.ResolveDiscarded},
		{"pull request closed", func(f *fakeRepo, _ *fakeResolutions) { f.pulls[laterPR].state = "closed" }, route.ResolveDiscarded},
		{"pull request moved", func(f *fakeRepo, _ *fakeResolutions) { f.pulls[laterPR].head = baseTip }, route.ResolveDiscarded},
		{"side branch gone", func(f *fakeRepo, _ *fakeResolutions) { delete(f.refs, side) }, route.ResolveFailed},
		{"nothing pushed", func(f *fakeRepo, _ *fakeResolutions) { f.refs[side] = prHead }, route.ResolveFailed},
		{"sibling not merged in", func(f *fakeRepo, _ *fakeResolutions) { delete(f.holds, sideHead+">"+sibHead) }, route.ResolveFailed},
		{"head not held", func(f *fakeRepo, _ *fakeResolutions) { delete(f.holds, sideHead+">"+prHead) }, route.ResolveFailed},
		{"base gone", func(f *fakeRepo, _ *fakeResolutions) { delete(f.refs, "main") }, route.ResolveFailed},
		{"holds commit refused", func(f *fakeRepo, _ *fakeResolutions) { f.status["commit"] = http.StatusForbidden }, route.ResolveFailed},
		{"base conflicts", func(f *fakeRepo, _ *fakeResolutions) { f.status["merge"] = http.StatusConflict }, route.ResolveFailed},
		{"merge refused", func(f *fakeRepo, _ *fakeResolutions) { f.status["merge"] = http.StatusForbidden }, route.ResolveFailed},
		{"fast-forward refused", func(f *fakeRepo, _ *fakeResolutions) { f.status["move-ref"] = http.StatusUnprocessableEntity }, route.ResolveFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, l := pendingReplay(t)
			c.setup(f, l)
			before := f.pulls[laterPR].head
			var kicks []string
			if err := resolveExecutor(f, l, &kicks).Execute(context.Background(), speculation(action.SiblingReplay)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(l.settled, []string{c.want + " kelos/vikunja-5"}) || !slices.Equal(kicks, []string{"sperano/vigie main"}) {
				t.Errorf("settled %v kicks %v, want %s and a kick of main", l.settled, kicks, c.want)
			}
			if _, exists := f.refs[side]; exists || f.pulls[laterPR].head != before {
				t.Errorf("side branch left %v, head %s, want it deleted and the head unchanged", exists, f.pulls[laterPR].head)
			}
		})
	}
}

// TestReplayFastForwardRefusedButLanded: a refused fast-forward whose
// re-read finds the pull request at the merge (an earlier attempt's) is
// replayed.
func TestReplayFastForwardRefusedButLanded(t *testing.T) {
	f, l := pendingReplay(t)
	f.status["move-ref"] = http.StatusUnprocessableEntity
	f.onStatus = func(op string) {
		if op == "move-ref" {
			f.pulls[laterPR].head = sideMerge
		}
	}
	if err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingReplay)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.settled, []string{"replayed kelos/vikunja-5"}) {
		t.Errorf("settled %v, want replayed", l.settled)
	}
}

// TestReplayAlreadyFastForwarded: a pull request already at the side
// branch's head (an attempt whose answer was lost) is replayed with no
// further write but the side branch's delete.
func TestReplayAlreadyFastForwarded(t *testing.T) {
	f, l := pendingReplay(t)
	f.pulls[laterPR].head, f.refs[prBranch] = sideHead, sideHead
	if err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingReplay)); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); !slices.Equal(got, []string{"DELETE " + sideRef}) || !slices.Equal(l.settled, []string{"replayed kelos/vikunja-5"}) {
		t.Errorf("writes %v settled %v, want replayed with only the delete", got, l.settled)
	}
}

// TestReplayErrorRetries: a server error on a replay step is retried,
// settling nothing and keeping the side branch.
func TestReplayErrorRetries(t *testing.T) {
	f, l := pendingReplay(t)
	f.status["merge"] = http.StatusBadGateway
	err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(action.SiblingReplay))
	if _, exists := f.refs[side]; err == nil || worker.IsPermanent(err) || l.settled != nil || !exists {
		t.Errorf("err %v settled %v side kept %v, want a retry", err, l.settled, exists)
	}
}

// TestSettledResolutionOnlyDeletesItsBranch: a replay or discard of a
// resolution settled already (its delete failed before) deletes the side
// branch and nothing else.
func TestSettledResolutionOnlyDeletesItsBranch(t *testing.T) {
	for _, kind := range []action.Kind{action.SiblingReplay, action.SiblingDiscard} {
		f, l := pendingReplay(t)
		l.outcomes[resKey] = route.ResolveReplayed
		l.run = store.ResolveRun{Found: true, State: "active"}
		if err := resolveExecutor(f, l, new([]string)).Execute(context.Background(), speculation(kind)); err != nil {
			t.Fatal(err)
		}
		if got := f.wrote(); !slices.Equal(got, []string{"DELETE " + sideRef}) || l.settled != nil {
			t.Errorf("%s: writes %v settled %v, want only the delete", kind, got, l.settled)
		}
	}
}

// TestSettledApplied: a replay or discard is done once its resolution is
// settled and its side branch gone; a resolution the ledger lacks is a
// permanent error.
func TestSettledApplied(t *testing.T) {
	cases := []struct {
		name      string
		outcome   *string
		branch    bool
		done      bool
		permanent bool
	}{
		{"settled, branch gone", ptr(route.ResolveDiscarded), false, true, false},
		{"settled, branch left", ptr(route.ResolveDiscarded), true, false, false},
		{"pending", ptr(""), true, false, false},
		{"unrecorded", nil, true, false, true},
	}
	for _, c := range cases {
		f, l := newFakeRepo(t), newFakeResolutions()
		if c.outcome != nil {
			l.outcomes[resKey] = *c.outcome
		}
		if !c.branch {
			delete(f.refs, side)
		}
		done, err := resolveExecutor(f, l, new([]string)).Recover(context.Background(), speculation(action.SiblingDiscard))
		if done != c.done || worker.IsPermanent(err) != c.permanent || (err != nil) != c.permanent {
			t.Errorf("%s: applied %v, %v", c.name, done, err)
		}
	}
}

func ptr(s string) *string { return &s }

// TestDiscardWaitsForTheRunThenFallsBack: a discard waits for a run that
// may still push, then settles the resolution discarded, deletes its
// side branch and kicks the conflict reconciliation.
func TestDiscardWaitsForTheRunThenFallsBack(t *testing.T) {
	f, l := pendingReplay(t)
	l.run = store.ResolveRun{Found: true, State: "active"}
	var kicks []string
	ex := resolveExecutor(f, l, &kicks)
	err := ex.Execute(context.Background(), speculation(action.SiblingDiscard))
	if _, deferred := worker.DeferredLimit(err); !deferred || len(f.wrote()) != 0 {
		t.Fatalf("err %v writes %v, want deferred", err, f.wrote())
	}
	l.run = store.ResolveRun{Found: true, State: store.RunFinished, Phase: kelos.PhaseFailed}
	if err := ex.Execute(context.Background(), speculation(action.SiblingDiscard)); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); !slices.Equal(got, []string{"DELETE " + sideRef}) ||
		!slices.Equal(l.settled, []string{"discarded kelos/vikunja-5"}) || !slices.Equal(kicks, []string{"sperano/vigie main"}) {
		t.Errorf("writes %v settled %v kicks %v, want discarded, deleted and kicked", got, l.settled, kicks)
	}
}

// TestSpeculationNeedsItsLedger: without a resolution ledger the writes
// fail for good, as a malformed action does.
func TestSpeculationNeedsItsLedger(t *testing.T) {
	f := newFakeRepo(t)
	bad := speculation(action.SiblingReplay)
	bad.Detail = "9@nothex"
	for _, c := range []struct {
		ex *Executor
		a  action.Action
	}{{&Executor{W: f.writer()}, speculation(action.SiblingResolve)}, {resolveExecutor(f, newFakeResolutions(), new([]string)), bad}} {
		if err := c.ex.Execute(context.Background(), c.a); !worker.IsPermanent(err) {
			t.Errorf("%s %s: err %v, want permanent", c.a.Kind, c.a.Detail, err)
		}
	}
}
