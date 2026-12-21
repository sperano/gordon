package lifecycle

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// fakeRows are task rows by Gordon id, with their status, as the store's
// TaskByID reads them (store.ErrNoTask for an id naming none); err fails
// every read, and reads counts them.
type fakeRows struct {
	status map[int64]store.TaskStatus
	err    error
	reads  int
}

func (f *fakeRows) TaskByID(_ context.Context, id int64) (store.TaskRow, error) {
	f.reads++
	if f.err != nil {
		return store.TaskRow{}, f.err
	}
	s, ok := f.status[id]
	if !ok {
		return store.TaskRow{}, store.ErrNoTask
	}
	return store.TaskRow{ID: id, Status: s}, nil
}

// TaskAgent reads the agent of the task's row, store.ErrNoTaskRow
// without one.
func (g *fakeGordon) TaskAgent(_ context.Context, key int64) (string, error) {
	defer g.lock()()
	t, ok := g.tasks[key]
	if !ok {
		return "", store.ErrNoTaskRow
	}
	return t.row.Agent, g.fail
}

// WithSetAgent records the lock's target and key, then, unless the
// action is superseded, runs swap and writes the row's agent (a key
// naming no task writes nothing), as the store does.
func (g *fakeGordon) WithSetAgent(ctx context.Context, target, key string, id int64, agent string,
	swap func(context.Context) error) (bool, error) {
	return g.underLock(ctx, target, key, swap, func(t *gordonTask) {
		t.row.Agent = agent
		g.writes = append(g.writes, fmt.Sprintf("agent %d %s", id, agent))
	}, id)
}

// TaskProject reads the project of the task's row, store.ErrNoTaskRow
// without one.
func (g *fakeGordon) TaskProject(_ context.Context, key int64) (string, error) {
	defer g.lock()()
	t, ok := g.tasks[key]
	if !ok {
		return "", store.ErrNoTaskRow
	}
	return t.row.Project, g.fail
}

// LiveTaskRuns names the task's live runs, as set in live.
func (g *fakeGordon) LiveTaskRuns(_ context.Context, key int64) ([]string, error) {
	defer g.lock()()
	return g.live[key], g.failLive
}

// WithMoveTask is WithSetAgent's twin for the row's project.
func (g *fakeGordon) WithMoveTask(ctx context.Context, target, key string, id int64, project string,
	move func(context.Context) error) (bool, error) {
	return g.underLock(ctx, target, key, move, func(t *gordonTask) {
		t.row.Project = project
		g.writes = append(g.writes, fmt.Sprintf("project %d %s", id, project))
	}, id)
}

func (g *fakeGordon) underLock(ctx context.Context, target, key string, fn func(context.Context) error,
	write func(*gordonTask), id int64) (bool, error) {
	g.mu.Lock()
	g.target, g.key = target, key
	superseded, err := g.superseded, g.fail
	g.mu.Unlock()
	if superseded || err != nil {
		return superseded, err
	}
	if err := fn(ctx); err != nil {
		return false, err
	}
	defer g.lock()()
	if t, ok := g.tasks[id]; ok {
		write(t)
	}
	return false, nil
}
