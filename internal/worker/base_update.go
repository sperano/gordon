package worker

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// BaseUpdateReader reads what tells Gordon's branch update of a pull
// request apart from any other push: its recorded branch updates (the
// store), a commit's parents, two refs' comparison and a head's check
// runs (GitHub).
type BaseUpdateReader interface {
	BranchUpdates(ctx context.Context, repo string, number int) ([]route.BranchUpdate, error)
	Parents(ctx context.Context, repo, commit string) ([]string, error)
	Compare(ctx context.Context, repo, base, head string) (Comparison, error)
	CheckRuns(ctx context.Context, repo, commit string) ([]event.CheckRun, error)
}

// mergeParents are the parents of a branch update's merge commit: the
// head it updated, then the base.
const mergeParents = 2

// readBaseUpdate reads whether the fresh pull request's head is Gordon's
// branch update of an earlier head: a merge commit whose first parent is
// a head Gordon recorded updating and which brings in only the base
// branch (baseOnlyMerge), with that head's check runs. Nothing is read
// from GitHub for a pull request Gordon never updated.
func (s StateReader) readBaseUpdate(ctx context.Context, st *route.State) error {
	if s.BaseUpdates == nil || st.PullRequest == nil {
		return nil
	}
	pr := *st.PullRequest
	ups, err := s.BaseUpdates.BranchUpdates(ctx, pr.Repository, pr.Number)
	if err != nil || !slices.ContainsFunc(ups, func(u route.BranchUpdate) bool { return u.Result == route.UpdateUpdated }) {
		return err
	}
	parents, err := s.BaseUpdates.Parents(ctx, pr.Repository, pr.HeadSHA)
	if err != nil || len(parents) != mergeParents || !slices.ContainsFunc(ups, func(u route.BranchUpdate) bool {
		return u.Result == route.UpdateUpdated && u.From == parents[0]
	}) {
		return err
	}
	if ok, err := s.baseOnlyMerge(ctx, pr, parents[0], parents[1], pr.HeadSHA); err != nil || !ok {
		return err
	}
	checks, err := s.BaseUpdates.CheckRuns(ctx, pr.Repository, parents[0])
	if err != nil {
		return err
	}
	st.BaseUpdate = &route.BaseUpdate{From: parents[0], Checks: checks}
	return nil
}
