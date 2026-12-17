package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// ResolveTask is the ledger key (task_key) of the task ref names by its
// Gordon id, 0 when there is no such row.
func (s *Store) ResolveTask(ctx context.Context, ref run.TaskRef) (int64, error) {
	return resolveTask(ctx, s.pool, ref)
}

func resolveTask(ctx context.Context, q querier, ref run.TaskRef) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT task_key FROM tasks WHERE id = $1`, ref.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// RunTask is the Gordon id the new runs of the task of ledger key taskID
// are named and branched by (run.Identity.GordonTaskID): a task without
// a row first gets one from seed, in the backlog (seedTaskSQL; the
// decision's status change then moves it), so that every run is led by
// a Gordon id.
func (l *Ledger) RunTask(taskID int64, seed route.TaskSeed) int64 {
	if l.Err != nil {
		return 0
	}
	if _, err := l.q.Exec(l.ctx, seedTaskSQL, taskID, seed.Project, seed.Title, route.StatusBacklog,
		string(ModeOf(seed.Mode)), DefaultFixSuggestions, string(profile.TargetOf(seed.Mode))); err != nil {
		l.Err = err
		return 0
	}
	var id int64
	err := l.q.QueryRow(l.ctx, `SELECT id FROM tasks WHERE task_key = $1`, taskID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0
	}
	if err != nil {
		l.Err = err
	}
	return id
}
