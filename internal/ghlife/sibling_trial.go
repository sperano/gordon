package ghlife

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// SiblingMerges records the sibling trial merges and branch updates
// (store.Store) and tells the ones recorded.
type SiblingMerges interface {
	TrialMerged(ctx context.Context, repo string, number int, head string, sibling int, siblingHead string) (bool, error)
	RecordTrialMerge(ctx context.Context, r store.TrialMergeRecord) error
	BranchUpdates(ctx context.Context, repo string, number int) ([]route.BranchUpdate, error)
	RecordBranchUpdate(ctx context.Context, r store.BranchUpdateRecord) error
}

// TrialBranchPrefix leads the name of a trial merge's short-lived
// branch: GitHub's merges API takes only a branch as its base.
const TrialBranchPrefix = "gordon-trial-"

// trialMessage is the message of a trial merge's commits: [skip ci]
// keeps a push-triggered workflow from running on the branch.
const trialMessage = "[skip ci] Gordon trial merge"

// trialDeleteTimeout bounds a trial branch's deletion, which runs past
// the attempt's own deadline or cancellation.
const trialDeleteTimeout = 30 * time.Second

// errNoSiblingMerges is a sibling write with no ledger to record it.
var errNoSiblingMerges = errors.New("no sibling merge ledger")

// trialSpec is what a trial-merge names: the sibling pull request and
// its head, merged into the head the action's Value names.
type trialSpec struct {
	head, siblingHead string
	sibling           int
}

func parseTrial(a action.Action) (trialSpec, error) { return parseHeads(a, "trial merge") }

// parseHeads reads an action naming a head (its Value) and a sibling
// pull request's head (its Detail, "<sibling>@<sibling head>"); what
// names the action in a refusal.
func parseHeads(a action.Action, what string) (trialSpec, error) {
	n, sibHead, ok := strings.Cut(a.Detail, "@")
	sib, err := strconv.Atoi(n)
	if !ok || err != nil || sib <= 0 || !sha.MatchString(sibHead) || !sha.MatchString(a.Value) {
		return trialSpec{}, outcome.Permanent(fmt.Errorf("%s %q of %q", what, a.Value, a.Detail))
	}
	return trialSpec{head: a.Value, siblingHead: sibHead, sibling: sib}, nil
}

// trialApplied reports nothing left to try: the trial is recorded, or
// the pull request merged, closed or moved to another head (whose own
// decision tries it again).
func (e *Executor) trialApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	ts, err := parseTrial(a)
	if err != nil {
		return false, err
	}
	if e.Siblings == nil {
		return false, outcome.Permanent(errNoSiblingMerges)
	}
	done, err := e.Siblings.TrialMerged(ctx, t.FullName(), int(t.N), ts.head, ts.sibling, ts.siblingHead)
	if err != nil || done {
		return done, err
	}
	p, err := e.pullState(ctx, t)
	return err == nil && (p.Merged || p.State != pullOpen || p.Head.SHA != ts.head), err
}

// trialMerge merges the sibling's head into the pull request's head on a
// short-lived branch, within the conflict runs' bounds, and records
// whether GitHub merged it cleanly. Any attempt starts over: its branch
// is created again (or moved) and always deleted.
func (e *Executor) trialMerge(ctx context.Context, a action.Action, t Target) error {
	ts, _ := parseTrial(a)
	if err := e.Bounds.hold(ctx); err != nil {
		return err
	}
	p, err := e.pullState(ctx, t)
	if err != nil {
		return err
	}
	result, err := e.tryMerge(ctx, t, ts)
	if err != nil {
		return err
	}
	pr := event.PullRequest{Repository: t.FullName(), Number: int(t.N), HeadSHA: ts.head, HeadRef: p.Head.Ref}
	return e.Siblings.RecordTrialMerge(ctx, store.TrialMergeRecord{PR: pr, Sibling: ts.sibling,
		SiblingHead: ts.siblingHead, Result: result})
}

// trialBranch is the trial's branch name: the pull request and both heads.
func trialBranch(t Target, ts trialSpec) string {
	return fmt.Sprintf("%s%d-%s-%d-%s", TrialBranchPrefix, t.N, notice.ShortSHA(ts.head), ts.sibling,
		notice.ShortSHA(ts.siblingHead))
}

// tryMerge makes the trial and deletes its branch: clean, conflict, or
// failed for any other refusal; an error is retried, the delete's joined
// to the merge's when both failed. The branch is
// deleted even once the attempt timed out or was cancelled, so a trial
// whose retries run out leaves no branch behind.
func (e *Executor) tryMerge(ctx context.Context, t Target, ts trialSpec) (string, error) {
	branch := trialBranch(t, ts)
	result, err := e.mergeOnBranch(ctx, t, ts, branch)
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), trialDeleteTimeout)
	defer cancel()
	if derr := e.deleteBranch(dctx, t, branch); derr != nil {
		return "", errors.Join(err, derr)
	}
	return result, err
}

// mergeOnBranch points branch at a [skip ci] commit of the head's tree
// (its parent the head, so the merge is the heads'), then merges the
// sibling's head into it.
func (e *Executor) mergeOnBranch(ctx context.Context, t Target, ts trialSpec, branch string) (string, error) {
	commit, err := e.skipCICommit(ctx, t, ts.head)
	if err != nil {
		return refused(err)
	}
	if err := e.pointBranch(ctx, t, branch, commit); err != nil {
		return refused(err)
	}
	body := map[string]string{"base": branch, "head": ts.siblingHead, "commit_message": trialMessage}
	err = e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPost, path("repos", t.Owner, t.Name, "merges"), body, nil)
	if err == nil {
		err = ctx.Err()
	}
	var st *ErrStatus
	if errors.As(err, &st) && st.Status == http.StatusConflict {
		return route.TrialConflict, nil
	}
	if err != nil {
		return refused(err)
	}
	return route.TrialClean, nil
}

// refused is a step's error as the trial's outcome: GitHub's refusal (a
// permanent 4xx: a permission the App lacks, a head gone) fails the
// trial; any other error is retried.
func refused(err error) (string, error) {
	var st *ErrStatus
	if errors.As(err, &st) && outcome.IsPermanent(err) {
		return route.TrialFailed, nil
	}
	return "", err
}

// skipCICommit creates a commit of head's tree whose only parent is head.
func (e *Executor) skipCICommit(ctx context.Context, t Target, head string) (string, error) {
	var c struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	p := path("repos", t.Owner, t.Name, "git", "commits", head)
	if err := e.W.REST(ctx, t.Repo, contentsRead, http.MethodGet, p, nil, &c); err != nil {
		return "", err
	}
	var made struct {
		SHA string `json:"sha"`
	}
	body := map[string]any{"message": trialMessage, "tree": c.Tree.SHA, "parents": []string{head}}
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPost, path("repos", t.Owner, t.Name, "git", "commits"), body, &made)
	return made.SHA, err
}

// pointBranch creates branch at commit, or moves it there when an
// earlier attempt left it.
func (e *Executor) pointBranch(ctx context.Context, t Target, branch, commit string) error {
	body := map[string]string{"ref": "refs/heads/" + branch, "sha": commit}
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPost, path("repos", t.Owner, t.Name, "git", "refs"), body, nil)
	var st *ErrStatus
	if !errors.As(err, &st) || st.Status != http.StatusUnprocessableEntity {
		return err
	}
	return e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodPatch, path("repos", t.Owner, t.Name, "git", "refs", "heads", branch),
		map[string]any{"sha": commit, "force": true}, nil)
}

// deleteBranch deletes branch; one already gone (404, or GitHub's 422
// for a missing ref) is no error.
func (e *Executor) deleteBranch(ctx context.Context, t Target, branch string) error {
	err := e.W.REST(ctx, t.Repo, githubapp.Merge, http.MethodDelete, path("repos", t.Owner, t.Name, "git", "refs", "heads", branch), nil, nil)
	var st *ErrStatus
	if errors.As(err, &st) && (st.Status == http.StatusNotFound || st.Status == http.StatusUnprocessableEntity) {
		return nil
	}
	return err
}
