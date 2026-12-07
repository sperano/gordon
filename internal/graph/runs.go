package graph

import (
	"cmp"
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

const (
	// MaxTaskRunStreams is the most run streams a task answers: the most
	// recently created.
	MaxTaskRunStreams = 100
	// MaxRunEventLimit is the most events a run event page holds: the
	// transcript's, so ErrBadLimit names it.
	MaxRunEventLimit = MaxTranscriptLimit
	// DefaultRunEventLimit is the schema's default limit, for a caller
	// passing null.
	DefaultRunEventLimit = 500
)

// siblings reads the other subtasks of task id's parents, by id, each
// once.
func (r *Resolver) siblings(ctx context.Context, id int64) ([]TaskSummary, error) {
	related, err := r.Store.RelatedViews(ctx, id)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{id: true}
	out := []TaskSummary{}
	for _, p := range related {
		if p.Kind != store.RelatedParent {
			continue
		}
		children, err := r.Store.RelatedViews(ctx, p.Task.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range children {
			if c.Kind != store.RelatedSubtask || seen[c.Task.ID] {
				continue
			}
			seen[c.Task.ID] = true
			s, err := Summary(c.Task)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b TaskSummary) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// runStreams reads a Vikunja task's stored run streams.
func (r *Resolver) runStreams(ctx context.Context, vikunjaID int) ([]RunStream, error) {
	views, err := r.Store.TaskRunStreams(ctx, int64(vikunjaID), MaxTaskRunStreams)
	if err != nil {
		return nil, err
	}
	out := make([]RunStream, len(views))
	for i, v := range views {
		out[i] = Stream(v)
	}
	return out, nil
}

// Stream is the RunStream of a stored stream.
func Stream(v store.RunStreamView) RunStream {
	s := RunStream{TaskUID: v.TaskUID, RunName: v.RunName, Attempts: make([]string, len(v.Attempts)),
		Events: v.Events, Dropped: int(v.Dropped), SourceDropped: int(v.SourceDropped), Ended: v.Ended,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if v.Run != nil {
		run := string(v.Run)
		s.Run = &run
	}
	for i, a := range v.Attempts {
		s.Attempts[i] = string(a.Body)
	}
	return s
}

// runEvents reads a page of run stream uid's stored events.
func (r *Resolver) runEvents(ctx context.Context, uid string, after *ID, limit *int) (*RunEventPage, error) {
	n := DefaultRunEventLimit
	if limit != nil {
		n = *limit
	}
	if n < 1 || n > MaxRunEventLimit {
		return nil, ErrBadLimit
	}
	var from int64
	if after != nil {
		from = int64(*after)
	}
	events, err := r.Store.RunEvents(ctx, uid, from, n)
	if err != nil {
		return nil, err
	}
	page := &RunEventPage{Events: make([]RunEvent, len(events))}
	for i, e := range events {
		page.Events[i] = RunEvent{Pos: ID(e.Pos), Event: string(e.Body)}
	}
	if len(events) == n {
		last := ID(events[len(events)-1].Pos)
		page.Next = &last
	}
	return page, nil
}

// RunEventRows is the most rows a run event page of limit reads: the
// default for nil, capped to 1 to MaxRunEventLimit (the resolver refuses
// a limit outside, with its own error rather than the bound's).
func RunEventRows(limit *int) int {
	n := DefaultRunEventLimit
	if limit != nil {
		n = *limit
	}
	return min(max(n, 1), MaxRunEventLimit)
}
