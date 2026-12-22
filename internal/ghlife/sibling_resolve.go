package ghlife

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// SiblingResolutions records the speculative resolutions of sibling pull
// requests and reads where each one's run stands (store.Store).
type SiblingResolutions interface {
	StartResolution(ctx context.Context, pr event.PullRequest, sibling int, siblingHead string) (bool, error)
	RefuseResolution(ctx context.Context, k store.ResolutionKey, headRef string) error
	SettleResolution(ctx context.Context, k store.ResolutionKey, headRef, outcome string) (bool, error)
	Resolution(ctx context.Context, k store.ResolutionKey) (route.Resolution, error)
	ResolveRunOf(ctx context.Context, k store.ResolutionKey) (store.ResolveRun, error)
}

// errNoResolutions is a speculative resolution's write with no ledger.
var errNoResolutions = errors.New("no speculative resolution ledger")

// errResolving is a replay or discard waiting for the resolution's run.
var errResolving = errors.New("the speculative resolution's run is not finished")

// speculation reads a speculative resolution's action: its heads and
// their resolution's key.
func (e *Executor) speculation(a action.Action, t Target) (trialSpec, store.ResolutionKey, error) {
	if err := pullTarget(a, t); err != nil {
		return trialSpec{}, store.ResolutionKey{}, err
	}
	ts, err := parseHeads(a, string(a.Kind))
	if err != nil {
		return trialSpec{}, store.ResolutionKey{}, err
	}
	if e.Resolutions == nil {
		return trialSpec{}, store.ResolutionKey{}, outcome.Permanent(errNoResolutions)
	}
	k := store.ResolutionKey{Repository: t.FullName(), Number: int(t.N), Head: ts.head, Sibling: ts.sibling,
		SiblingHead: ts.siblingHead}
	return ts, k, nil
}

// siblingOf is the sibling pull request of t's repository.
func siblingOf(t Target, sibling int) Target {
	return Target{Repo: t.Repo, Kind: t.Kind, N: int64(sibling)}
}

// sideBranch is the resolution's side branch.
func sideBranch(t Target, ts trialSpec) string {
	return route.SideBranch(int(t.N), ts.head, ts.sibling, ts.siblingHead)
}

// headsMoved reports the pull request or the sibling no longer open at
// the heads the resolution names: there is nothing to resolve (a new
// head gets its own decision).
func (e *Executor) headsMoved(ctx context.Context, t Target, ts trialSpec) (bool, error) {
	p, err := e.pullState(ctx, t)
	if err != nil || p.Merged || p.State != pullOpen || p.Head.SHA != ts.head {
		return err == nil, err
	}
	s, err := e.pullState(ctx, siblingOf(t, ts.sibling))
	return err == nil && (s.Merged || s.State != pullOpen || s.Head.SHA != ts.siblingHead), err
}

// resolveApplied reports nothing left to start: the resolution is
// recorded, or a head moved.
func (e *Executor) resolveApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	ts, k, err := e.speculation(a, t)
	if err != nil {
		return false, err
	}
	if _, err := e.Resolutions.Resolution(ctx, k); !errors.Is(err, store.ErrNoResolution) {
		return err == nil, err
	}
	return e.headsMoved(ctx, t, ts)
}

// resolve starts a speculative resolution its applied check found both
// heads still open for, within the conflict runs' bounds: its side
// branch at the pull request's head, then its record and the delivery
// its run is decided from (which checks the head again). A side branch GitHub
// refuses records the resolution failed, so it is not tried again.
func (e *Executor) resolve(ctx context.Context, a action.Action, t Target) error {
	ts, k, _ := e.speculation(a, t)
	if err := e.Bounds.hold(ctx); err != nil {
		return err
	}
	p, err := e.pullState(ctx, t)
	if err != nil {
		return err
	}
	if err := e.pointBranch(ctx, t, sideBranch(t, ts), ts.head); err != nil {
		if result, err := refused(err); err != nil || result == "" {
			return err
		}
		return e.Resolutions.RefuseResolution(ctx, k, p.Head.Ref)
	}
	pr := event.PullRequest{Repository: t.FullName(), Number: int(t.N), HeadSHA: ts.head, HeadRef: p.Head.Ref,
		State: event.PullRequestOpen}
	_, err = e.Resolutions.StartResolution(ctx, pr, ts.sibling, ts.siblingHead)
	return err
}

// runOutcome is where the resolution's run stands: Deferred while it may
// still push (queued, running), "" once it succeeded, ResolveFailed once
// it failed or when none was started (its delivery decided without one).
func (e *Executor) runOutcome(ctx context.Context, k store.ResolutionKey) (string, error) {
	r, err := e.Resolutions.ResolveRunOf(ctx, k)
	switch {
	case err != nil:
		return "", err
	case r.Queued || (r.Found && r.State != store.RunFinished):
		return "", outcome.Deferred(errResolving, "", 0)
	case !r.Found || r.Phase != kelos.PhaseSucceeded:
		return route.ResolveFailed, nil
	}
	return "", nil
}

// settledApplied reports a replay or discard done: the resolution is
// settled and its side branch gone.
func (e *Executor) settledApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	ts, k, err := e.speculation(a, t)
	if err != nil {
		return false, err
	}
	res, err := e.Resolutions.Resolution(ctx, k)
	if err != nil || res.Outcome == "" {
		return false, notRecorded(err)
	}
	_, exists, err := e.refHead(ctx, t, sideBranch(t, ts))
	return err == nil && !exists, err
}

// notRecorded is a replay or discard of a resolution the ledger lacks:
// the gate queues neither for one, so it is never written.
func notRecorded(err error) error {
	if errors.Is(err, store.ErrNoResolution) {
		return outcome.Permanent(err)
	}
	return err
}

// discard settles a resolution a moved head made stale, once its run no
// longer pushes, and deletes its side branch: the conflict run takes
// over (the conflict reconciliation is kicked).
func (e *Executor) discard(ctx context.Context, a action.Action, t Target) error {
	return e.settleWith(ctx, a, t, func(ctx context.Context, _ trialSpec, k store.ResolutionKey) (string, error) {
		if _, err := e.runOutcome(ctx, k); err != nil {
			return "", err
		}
		return route.ResolveDiscarded, nil
	})
}

// settleWith settles the resolution with the outcome decide picks, unless
// it is settled already (a retry after its branch delete failed), then
// deletes its side branch. A fallback kicks the conflict reconciliation
// of the pull request's base.
func (e *Executor) settleWith(ctx context.Context, a action.Action, t Target,
	decide func(context.Context, trialSpec, store.ResolutionKey) (string, error)) error {
	ts, k, _ := e.speculation(a, t)
	res, err := e.Resolutions.Resolution(ctx, k)
	if err != nil {
		return notRecorded(err)
	}
	if res.Outcome == "" {
		outcome, err := decide(ctx, ts, k)
		if err != nil {
			return err
		}
		if err := e.record(ctx, t, k, outcome); err != nil {
			return err
		}
	}
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), trialDeleteTimeout)
	defer cancel()
	return e.deleteBranch(dctx, t, sideBranch(t, ts))
}

// record settles the resolution with outcome and, for a fallback, kicks
// the conflict reconciliation of the pull request's base.
func (e *Executor) record(ctx context.Context, t Target, k store.ResolutionKey, outcome string) error {
	p, err := e.pullState(ctx, t)
	if err != nil {
		return err
	}
	settled, err := e.Resolutions.SettleResolution(ctx, k, p.Head.Ref, outcome)
	if err == nil && settled && outcome != route.ResolveReplayed && e.Kick != nil {
		e.Kick(t.FullName(), p.Base.Ref)
	}
	return err
}

// refHead is the commit branch points at, false when it does not exist.
func (e *Executor) refHead(ctx context.Context, t Target, branch string) (string, bool, error) {
	b, err := compareRef(branch)
	if err != nil {
		return "", false, err
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	p := path("repos", t.Owner, t.Name, "git", "ref", "heads") + "/" + b
	err = e.W.REST(ctx, t.Repo, contentsRead, http.MethodGet, p, nil, &ref)
	var st *ErrStatus
	if errors.As(err, &st) && st.Status == http.StatusNotFound {
		return "", false, nil
	}
	return ref.Object.SHA, err == nil, err
}

// holds reports whether head holds commit: GitHub's comparison of the
// two says head is ahead of commit or the same commit.
func (e *Executor) holds(ctx context.Context, t Target, head, commit string) (bool, error) {
	var cmp struct {
		Status string `json:"status"`
	}
	p := path("repos", t.Owner, t.Name, "compare") + "/" + url.PathEscape(commit) + "..." + url.PathEscape(head) +
		"?per_page=1"
	if err := e.W.REST(ctx, t.Repo, contentsRead, http.MethodGet, p, nil, &cmp); err != nil {
		return false, err
	}
	return cmp.Status == "ahead" || cmp.Status == "identical", nil
}

// fastForward moves branch to commit only if that is a fast-forward:
// false when GitHub refuses it (the branch moved meanwhile, or a
// workflow file the App may not write).
func (e *Executor) fastForward(ctx context.Context, t Target, branch, commit string) (bool, error) {
	b, err := compareRef(branch)
	if err != nil {
		return false, err
	}
	p := path("repos", t.Owner, t.Name, "git", "refs", "heads") + "/" + b
	err = e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPatch, p, map[string]any{"sha": commit, "force": false}, nil)
	var st *ErrStatus
	if errors.As(err, &st) && outcome.IsPermanent(err) {
		return false, nil
	}
	return err == nil, err
}
