package lifecycle

import (
	"context"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// DraftSweepGrace is how long a follow-up must have finished, and its
// draft record have been written, before the sweep takes the draft as
// stale: longer than the observer's own mark-ready takes to run, so the
// sweep only catches what that one missed.
const DraftSweepGrace = 2 * time.Minute

// DraftSweepStore is the part of the store the draft sweep uses.
type DraftSweepStore interface {
	StaleDrafts(ctx context.Context, projects []store.RepositoryProject, grace time.Duration) ([]store.StaleDraft, error)
	QueueRunActions(ctx context.Context, inboxID int64, family run.Family, project string, actions []action.Action) error
}

// DraftSweep is the reconciler's backstop for Gordon's drafts: a draft
// whose follow-ups have all finished, the latest not Failed, gets a
// mark-ready on its latest run's generation. The observer queues one only
// for a run it sees Succeed; a run whose Task is deleted first (the
// succeeded-task cleaner), or that is cancelled, retracted or delivered
// into a live run, ends without it, and its draft would stay one, its new
// head never reviewed. The mark-ready decides when written, as the
// observer's does.
type DraftSweep struct {
	Store DraftSweepStore
	// Projects locate the follow-up runs of each repository.
	Projects []profile.Project
	Log      *slog.Logger
}

// Once queues the mark-ready of every stale draft.
func (d *DraftSweep) Once(ctx context.Context) error {
	projects := d.repositoryProjects()
	if len(projects) == 0 {
		return nil
	}
	stale, err := d.Store.StaleDrafts(ctx, projects, DraftSweepGrace)
	if err != nil {
		return err
	}
	for _, s := range stale {
		a := action.StaleReady(s.Repository, s.Number, s.Run, s.DraftedAt)
		if err := d.Store.QueueRunActions(ctx, s.InboxID, run.PRFollowUp, s.Project, []action.Action{a}); err != nil {
			return err
		}
		// Debug: a draft whose mark-ready failed for good is listed again
		// at each pass, its action queued once.
		d.Log.Debug("stale draft queued for ready", "repository", s.Repository, "pull_request", s.Number, "task", s.Run)
	}
	return nil
}

// repositoryProjects pairs each project that has a repository with it.
func (d *DraftSweep) repositoryProjects() []store.RepositoryProject {
	var out []store.RepositoryProject
	for _, p := range d.Projects {
		if p.Repository != "" {
			out = append(out, store.RepositoryProject{Repository: p.Repository, Project: p.Name})
		}
	}
	return out
}
