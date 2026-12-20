package buildqueue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// LiveTasks lists the build Tasks that have not ended, whatever their
// build's row says: a row leaves running (cancelled, failed past its
// deadline, put back to queued when its start could not be recorded)
// before its Task is gone, and that Task may still build and promote.
type LiveTasks interface {
	Live(ctx context.Context) ([]TaskRef, error)
}

// WithLiveTasks makes a tick hold every key, and count a slot, for each
// Task l lists whose row does not run it: the next build of the key
// starts once that Task ended or is gone. Without it, only the running
// rows hold their key.
func WithLiveTasks(l LiveTasks) Option {
	return func(s *Scheduler) { s.live = l }
}

// liveTasks reads s.live; none without one.
func (s *Scheduler) liveTasks(ctx context.Context) ([]TaskRef, error) {
	if s.live == nil {
		return nil, nil
	}
	live, err := s.live.Live(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the live build tasks: %w", err)
	}
	return live, nil
}

// anyClaimable: some pending row is due at now and the running rows
// leave a slot free, so a tick may claim one and needs the live Tasks.
// The live Tasks can only hold more keys and slots, never free one.
func (s *Scheduler) anyClaimable(ctx context.Context, now time.Time) (bool, error) {
	var active []store.ImageBuild
	err := s.store.Locked(ctx, func(tx Tx) (err error) {
		active, err = tx.ListActive(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	var running int
	var pendingDue bool
	for _, b := range active {
		switch {
		case b.State == store.BuildRunning:
			running++
		case isPending(b.State) && due(b, now):
			pendingDue = true
		}
	}
	return pendingDue && running < s.maxRunning, nil
}

// occupancy is what holds the keys and the slots: the running rows and
// the live Tasks no running row owns.
type occupancy struct {
	busy    map[key]bool
	running int
}

// occupied reads the occupancy of active and live in tx. A live Task of
// a row the store no longer has holds nothing: its key is unknown.
func occupied(ctx context.Context, tx Tx, active []store.ImageBuild, live []TaskRef) (occupancy, error) {
	o := occupancy{busy: map[key]bool{}}
	rows := make(map[string]store.ImageBuild, len(active))
	for _, b := range active {
		rows[b.ID] = b
		if b.State == store.BuildRunning {
			o.busy[keyOf(b)] = true
			o.running++
		}
	}
	seen := map[string]bool{}
	for _, t := range live {
		if seen[t.TaskName] {
			continue
		}
		seen[t.TaskName] = true
		b, found, err := liveRow(ctx, tx, rows, t.BuildID)
		if err != nil {
			return occupancy{}, err
		}
		if !found || runs(b, t) {
			continue
		}
		o.busy[keyOf(b)] = true
		o.running++
	}
	return o, nil
}

// liveRow finds the row id, in rows or else in tx.
func liveRow(ctx context.Context, tx Tx, rows map[string]store.ImageBuild, id string) (store.ImageBuild, bool, error) {
	if b, ok := rows[id]; ok {
		return b, true, nil
	}
	b, err := tx.FindRequest(ctx, id)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		return store.ImageBuild{}, false, nil
	case err != nil:
		return store.ImageBuild{}, false, err
	}
	return b, b.ID == id, nil
}

// runs: b is running t, its own Task (or one whose name its start has
// not recorded yet), already counted as a running row.
func runs(b store.ImageBuild, t TaskRef) bool {
	return b.State == store.BuildRunning && (b.TaskName == "" || b.TaskName == t.TaskName)
}
