package worker

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// PullRequestFiles records the agent pull requests Gordon reads and
// reads a task's siblings with theirs (store.Store).
type PullRequestFiles interface {
	RecordPullRequest(ctx context.Context, pr event.PullRequest, withFiles bool) error
	Siblings(ctx context.Context, ids []int64) ([]route.Sibling, error)
	// TrialMerges and BranchUpdates read what Gordon recorded of the
	// pull request's trial merges (of its head) and branch updates.
	TrialMerges(ctx context.Context, repo string, number int, head string) ([]route.TrialMerge, error)
	BranchUpdates(ctx context.Context, repo string, number int) ([]route.BranchUpdate, error)
	// Resolutions reads the pull request's speculative resolutions a
	// decision of its head needs (store.Store.Resolutions).
	Resolutions(ctx context.Context, repo string, number int, head string) ([]route.Resolution, error)
}

// recordPR records a pull request just read (none without a recorder)
// and applies it to its draft record (observeDraft).
func (s StateReader) recordPR(ctx context.Context, pr event.PullRequest, withFiles bool) error {
	if err := s.observeDraft(ctx, pr); err != nil {
		return err
	}
	if s.PRFiles == nil {
		return nil
	}
	return s.PRFiles.RecordPullRequest(ctx, pr, withFiles)
}

// readSiblings reads the subtasks of the parents of the readiness
// state's task, the task included: their index and done from each
// parent read fresh from Vikunja, the rest from the ledger. Parent is
// the lowest parent id. Nothing is read for a task without a parent or
// without a recorder.
func (s StateReader) readSiblings(ctx context.Context, rd *route.Readiness) error {
	parents := rd.Task.Relations.Parents
	if s.PRFiles == nil || len(parents) == 0 {
		return nil
	}
	vik := map[int64]event.Related{}
	var ids []int64
	for _, p := range parents {
		if rd.Parent == 0 || p.ID < rd.Parent {
			rd.Parent = p.ID
		}
		pt, err := s.Tasks.Task(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, sub := range pt.Relations.Subtasks {
			if _, seen := vik[sub.ID]; !seen {
				vik[sub.ID], ids = sub, append(ids, sub.ID)
			}
		}
	}
	if !slices.Contains(ids, rd.Task.ID) {
		ids = append(ids, rd.Task.ID)
	}
	sibs, err := s.PRFiles.Siblings(ctx, ids)
	if err != nil {
		return err
	}
	for i := range sibs {
		r := vik[sibs[i].Task]
		sibs[i].Index, sibs[i].Done = r.Index, r.Done
		if sibs[i].Task != rd.Task.ID {
			if err := s.refreshOverlapping(ctx, rd.PullRequest.Files, sibs[i].PRs); err != nil {
				return err
			}
		}
	}
	rd.Siblings = sibs
	return s.readSiblingMerges(ctx, rd)
}

// readSiblingMerges reads the recorded trial merges of the readiness
// state's head, and the branch updates and speculative resolutions of
// its pull request.
func (s StateReader) readSiblingMerges(ctx context.Context, rd *route.Readiness) error {
	pr := rd.PullRequest
	var err error
	if rd.Trials, err = s.PRFiles.TrialMerges(ctx, pr.Repository, pr.Number, pr.HeadSHA); err != nil {
		return err
	}
	if rd.BranchUpdates, err = s.PRFiles.BranchUpdates(ctx, pr.Repository, pr.Number); err != nil {
		return err
	}
	rd.Resolutions, err = s.PRFiles.Resolutions(ctx, pr.Repository, pr.Number, pr.HeadSHA)
	return err
}

// refreshOverlapping reads again from GitHub each of a sibling's pull
// requests recorded open that changes one of files, and records it: a
// merge or close whose event Gordon missed would otherwise hold this
// pull request's merge for good.
func (s StateReader) refreshOverlapping(ctx context.Context, files []string, prs []route.SiblingPR) error {
	for i, p := range prs {
		if p.State != route.PRStateOpen || !slices.ContainsFunc(p.Files, func(f string) bool { return slices.Contains(files, f) }) {
			continue
		}
		fresh, err := s.PRs.PullRequest(ctx, p.Repository, p.Number, false)
		if err != nil {
			return err
		}
		if err := s.recordPR(ctx, fresh, false); err != nil {
			return err
		}
		prs[i].State, prs[i].Head = route.PRStateOf(fresh), fresh.HeadSHA
	}
	return nil
}
