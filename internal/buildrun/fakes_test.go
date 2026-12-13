package buildrun

import (
	"context"
	"errors"
	"sync"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
)

const testNamespace = "kelos-agents"

// fakeQueue records the queued actions, each key once.
type fakeQueue struct {
	mu      sync.Mutex
	err     error
	actions []action.Action
	states  map[string]string
	// statesErr fails ImageBuildActionStates.
	statesErr error
}

func (q *fakeQueue) QueueImageBuildActions(_ context.Context, actions ...action.Action) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return q.err
	}
	for _, a := range actions {
		dup := false
		for _, have := range q.actions {
			dup = dup || have.Key == a.Key
		}
		if !dup {
			q.actions = append(q.actions, a)
		}
	}
	return nil
}

func (q *fakeQueue) ImageBuildActionStates(_ context.Context, keys []string) (map[string]string, error) {
	if q.statesErr != nil {
		return nil, q.statesErr
	}
	out := map[string]string{}
	for _, k := range keys {
		if s, ok := q.states[k]; ok {
			out[k] = s
		}
	}
	return out, nil
}

func (q *fakeQueue) keys() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []string
	for _, a := range q.actions {
		out = append(out, a.Key)
	}
	return out
}

// fakeBuilds is the builds table.
type fakeBuilds struct {
	rows    map[string]store.ImageBuild
	order   []string
	err     error
	listErr error
}

func newBuilds(rows ...store.ImageBuild) *fakeBuilds {
	f := &fakeBuilds{rows: map[string]store.ImageBuild{}}
	for _, b := range rows {
		f.rows[b.ID] = b
		f.order = append(f.order, b.ID)
	}
	return f
}

func (f *fakeBuilds) Get(_ context.Context, id string) (store.ImageBuild, error) {
	if f.err != nil {
		return store.ImageBuild{}, f.err
	}
	b, ok := f.rows[id]
	if !ok {
		return store.ImageBuild{}, store.ErrBuildNotFound
	}
	return b, nil
}

func (f *fakeBuilds) ListActive(context.Context) ([]store.ImageBuild, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []store.ImageBuild
	for _, id := range f.order {
		if b := f.rows[id]; !b.State.Finished() {
			out = append(out, b)
		}
	}
	return out, nil
}

// fakeCompleter records the results reported.
type fakeCompleter struct {
	results map[string]buildqueue.Result
	ids     []string
	err     error
}

func (c *fakeCompleter) Completed(_ context.Context, id string, r buildqueue.Result) error {
	if c.err != nil {
		return c.err
	}
	if c.results == nil {
		c.results = map[string]buildqueue.Result{}
	}
	c.results[id] = r
	c.ids = append(c.ids, id)
	return nil
}

var errBoom = errors.New("boom")
