package ghlife

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// replay replays a finished speculative resolution onto its pull
// request once the sibling merged with the head it was resolved against
// (route.ResolveReplayed), within the conflict runs' bounds; anything
// else settles it failed or discarded, and the conflict run takes over.
// Its side branch is deleted either way.
func (e *Executor) replay(ctx context.Context, a action.Action, t Target) error {
	return e.settleWith(ctx, a, t, func(ctx context.Context, ts trialSpec, k store.ResolutionKey) (string, error) {
		if err := e.Bounds.hold(ctx); err != nil {
			return "", err
		}
		if outcome, err := e.runOutcome(ctx, k); err != nil || outcome != "" {
			return outcome, err
		}
		return e.replayOnto(ctx, t, ts)
	})
}

// replayOnto checks the heads and the side branch, then brings the base
// into the side branch and fast-forwards the pull request to it. A side
// branch still at the pull request's head holds no resolution; the pull
// request already at the side branch's head is a replay an earlier
// attempt made.
func (e *Executor) replayOnto(ctx context.Context, t Target, ts trialSpec) (string, error) {
	p, err := e.pullState(ctx, t)
	if err != nil {
		return "", err
	}
	s, err := e.pullState(ctx, siblingOf(t, ts.sibling))
	if err != nil {
		return "", err
	}
	if p.Merged || p.State != pullOpen || !s.Merged || s.Head.SHA != ts.siblingHead {
		return route.ResolveDiscarded, nil
	}
	side, exists, err := e.refHead(ctx, t, sideBranch(t, ts))
	switch {
	case err != nil:
		return "", err
	case !exists, side == ts.head:
		return route.ResolveFailed, nil
	case p.Head.SHA == side:
		return route.ResolveReplayed, nil
	case p.Head.SHA != ts.head:
		return route.ResolveDiscarded, nil
	}
	if ok, err := e.resolved(ctx, t, ts, side); err != nil || !ok {
		return route.ResolveFailed, err
	}
	return e.mergeBase(ctx, t, ts, p)
}

// resolved reports a side branch the run resolved: holding both the pull
// request's head and the sibling's (the sibling's merged into it).
func (e *Executor) resolved(ctx context.Context, t Target, ts trialSpec, side string) (bool, error) {
	for _, commit := range []string{ts.head, ts.siblingHead} {
		if ok, err := e.holds(ctx, t, side, commit); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// mergeBase brings the base branch into the side branch, then
// fast-forwards the pull request to it. Gordon squash-merges, so the
// base holds the sibling's change but not its head: a plain merge would
// redo the conflict the run resolved. The base's tip is first recorded
// as holding the sibling's head (baseHolds), so the merge's base is that
// head and only what the base gained since the sibling, and the
// resolution, meet. A conflict there (the base moved on with a
// conflicting change) or a write GitHub refuses fails the replay.
func (e *Executor) mergeBase(ctx context.Context, t Target, ts trialSpec, p pullState) (string, error) {
	tip, exists, err := e.refHead(ctx, t, p.Base.Ref)
	if err != nil || !exists {
		return route.ResolveFailed, err
	}
	holds, err := e.baseHolds(ctx, t, p.Base.Ref, tip, ts)
	if err != nil {
		return failedIfRefused(err)
	}
	merged, err := e.mergeInto(ctx, t, sideBranch(t, ts), holds, p)
	if err != nil || merged == "" {
		return failedIfRefused(err)
	}
	ok, err := e.fastForward(ctx, t, p.Head.Ref, merged)
	if err != nil || ok {
		return replayedOr(err)
	}
	now, err := e.pullState(ctx, t)
	if err == nil && now.Head.SHA == merged {
		return route.ResolveReplayed, nil
	}
	return route.ResolveFailed, err
}

func replayedOr(err error) (string, error) {
	if err != nil {
		return "", err
	}
	return route.ResolveReplayed, nil
}

// failedIfRefused is a replay step's error as the replay's outcome:
// GitHub's refusal fails it; any other error is retried.
func failedIfRefused(err error) (string, error) {
	if err == nil {
		return route.ResolveFailed, nil
	}
	if result, err := refused(err); err != nil || result == "" {
		return "", err
	}
	return route.ResolveFailed, nil
}

// baseHoldsMessage is the message of the commit recording that the base
// branch holds the sibling's head (baseHolds).
func baseHoldsMessage(base string, ts trialSpec) string {
	return fmt.Sprintf("%s holds #%d at %s\n\nGordon squash-merged #%d: this commit records that %s holds its head, "+
		"so the merge that follows replays the resolution instead of redoing it.", base, ts.sibling,
		notice.ShortSHA(ts.siblingHead), ts.sibling, base)
}

// baseHolds creates a commit of the base tip's tree whose parents are
// the tip and the sibling's head: it changes nothing, and records that
// the base holds the sibling's head.
func (e *Executor) baseHolds(ctx context.Context, t Target, base, tip string, ts trialSpec) (string, error) {
	var c struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := e.W.REST(ctx, t.Repo, contentsRead, http.MethodGet, path("repos", t.Owner, t.Name, "git", "commits", tip), nil, &c); err != nil {
		return "", err
	}
	var made struct {
		SHA string `json:"sha"`
	}
	body := map[string]any{"message": baseHoldsMessage(base, ts), "tree": c.Tree.SHA, "parents": []string{tip, ts.siblingHead}}
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPost, path("repos", t.Owner, t.Name, "git", "commits"), body, &made)
	return made.SHA, err
}

// mergeInto merges commit into branch (GitHub's merges API) and returns
// the branch's new head: the merge commit, or the branch's head when it
// held commit already. "" with no error is a conflict.
func (e *Executor) mergeInto(ctx context.Context, t Target, branch, commit string, p pullState) (string, error) {
	var made struct {
		SHA string `json:"sha"`
	}
	msg := fmt.Sprintf("Merge branch '%s' into %s", p.Base.Ref, p.Head.Ref)
	body := map[string]string{"base": branch, "head": commit, "commit_message": msg}
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPost, path("repos", t.Owner, t.Name, "merges"), body, &made)
	var st *ErrStatus
	switch {
	case errors.As(err, &st) && st.Status == http.StatusConflict:
		return "", nil
	case err != nil:
		return "", err
	case made.SHA != "":
		return made.SHA, nil
	}
	head, exists, err := e.refHead(ctx, t, branch)
	if err == nil && !exists {
		return "", outcome.Permanent(fmt.Errorf("side branch %s gone", branch))
	}
	return head, err
}
