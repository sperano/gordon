package buildqueue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// pendingRelease is a requeue start could not write: the claimed build
// and the Task it stopped, if any.
type pendingRelease struct {
	build   store.ImageBuild
	stopped string
}

// remember keeps p for retryReleases, replacing an earlier entry of its
// build.
func (s *Scheduler) remember(p pendingRelease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreleased == nil {
		s.unreleased = map[string]pendingRelease{}
	}
	s.unreleased[p.build.ID] = p
}

// retryReleases retries, in build id order, the requeues start could not
// write. An entry is forgotten once its release commits, whether or not
// the row still needed it (release leaves a row another call moved on
// alone); one that fails again is kept for the next tick. This state lives
// in this process only: after a restart, Recover fails such a row with
// ReasonTaskLost.
func (s *Scheduler) retryReleases(ctx context.Context) error {
	var errs []error
	for _, p := range s.pendingReleases() {
		if err := s.releaseDetached(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("requeue %s: %w", p.build.ID, err))
			continue
		}
		s.forget(p)
	}
	return errors.Join(errs...)
}

// pendingReleases returns the remembered requeues, by build id.
func (s *Scheduler) pendingReleases() []pendingRelease {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]pendingRelease, 0, len(s.unreleased))
	for _, p := range s.unreleased {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b pendingRelease) int { return strings.Compare(a.build.ID, b.build.ID) })
	return out
}

// forget drops p, unless a later start of its build replaced it.
func (s *Scheduler) forget(p pendingRelease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.unreleased[p.build.ID]; ok && cur.build.Attempt == p.build.Attempt && cur.stopped == p.stopped {
		delete(s.unreleased, p.build.ID)
	}
}
