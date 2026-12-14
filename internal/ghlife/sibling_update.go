package ghlife

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// updateSpec is what an update-branch names: the head it updates (the
// action's Value) and the merged sibling pull request (its Detail).
type updateSpec struct {
	head    string
	sibling int
}

func parseUpdate(a action.Action) (updateSpec, error) {
	sib, err := strconv.Atoi(a.Detail)
	if err != nil || sib <= 0 || !sha.MatchString(a.Value) {
		return updateSpec{}, worker.Permanent(fmt.Errorf("branch update %q after %q", a.Value, a.Detail))
	}
	return updateSpec{head: a.Value, sibling: sib}, nil
}

// updateApplied reports nothing left to update: the update after this
// sibling is recorded, or the pull request merged, closed or moved to
// another head. A head that moved after an ambiguous update is not
// recorded as Gordon's: its push is reviewed, and its own decision
// updates it again if it misses the base.
func (e *Executor) updateApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	us, err := parseUpdate(a)
	if err != nil {
		return false, err
	}
	if e.Siblings == nil {
		return false, worker.Permanent(errNoSiblingMerges)
	}
	ups, err := e.Siblings.BranchUpdates(ctx, t.FullName(), int(t.N))
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(ups, func(u route.BranchUpdate) bool { return u.Sibling == us.sibling }) {
		return true, nil
	}
	p, err := e.pullState(ctx, t)
	return err == nil && (p.Merged || p.State != pullOpen || p.Head.SHA != us.head), err
}

// updateBranch merges the pull request's base into its head, pinned to
// the head (GitHub's update-branch), within the conflict runs' bounds,
// and records the outcome: current when the head already holds its
// base, conflict for GitHub's 422 on an unmoved head (the conflict
// reconciliation's run takes it), refused for any other refusal.
func (e *Executor) updateBranch(ctx context.Context, a action.Action, t Target) error {
	us, _ := parseUpdate(a)
	if err := e.Bounds.hold(ctx); err != nil {
		return err
	}
	p, err := e.pullState(ctx, t)
	if err != nil {
		return err
	}
	behind, err := e.behind(ctx, t, p.Base.Ref, us.head)
	if err != nil {
		return err
	}
	result := route.UpdateCurrent
	if behind {
		if result, err = e.putUpdate(ctx, t, us.head); err != nil || result == "" {
			return err
		}
	}
	pr := event.PullRequest{Repository: t.FullName(), Number: int(t.N), HeadSHA: us.head, HeadRef: p.Head.Ref}
	return e.Siblings.RecordBranchUpdate(ctx, store.BranchUpdateRecord{PR: pr, Sibling: us.sibling, Result: result})
}

// putUpdate asks GitHub to update the branch at head: updated, conflict
// or refused, or "" when the head moved meanwhile (its own decision
// follows).
func (e *Executor) putUpdate(ctx context.Context, t Target, head string) (string, error) {
	p := path("repos", t.Owner, t.Name, "pulls", fmt.Sprint(t.N), "update-branch")
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPut, p, map[string]string{"expected_head_sha": head}, nil)
	var st *ErrStatus
	switch {
	case err == nil:
		return route.UpdateUpdated, nil
	case !errors.As(err, &st) || !worker.IsPermanent(err):
		return "", err
	case st.Status != http.StatusUnprocessableEntity:
		return route.UpdateRefused, nil
	}
	fresh, err := e.pullState(ctx, t)
	if err != nil || fresh.Head.SHA != head {
		return "", err
	}
	return route.UpdateConflict, nil
}

// behind reports whether head misses commits of the base branch base.
func (e *Executor) behind(ctx context.Context, t Target, base, head string) (bool, error) {
	if base == "" || strings.Contains(base, "..") {
		return false, worker.Permanent(fmt.Errorf("base branch %q", base))
	}
	parts := strings.Split(base, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	var cmp struct {
		BehindBy int `json:"behind_by"`
	}
	p := path("repos", t.Owner, t.Name, "compare") + "/" + strings.Join(parts, "/") + "..." + url.PathEscape(head) + "?per_page=1"
	if err := e.W.REST(ctx, t.Repo, contentsRead, http.MethodGet, p, nil, &cmp); err != nil {
		return false, err
	}
	return cmp.BehindBy > 0, nil
}
