package graph

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/store"
)

// taskTags are a stored task's tags as the schema's, never nil (the
// field is a non-null list).
func taskTags(tags []store.TaskTag) []TaskTag {
	out := make([]TaskTag, len(tags))
	for i, g := range tags {
		out[i] = TaskTag{Name: g.Name, Color: g.Color}
	}
	return out
}

// tags reads the first store.MaxListedTags tags, by name.
func (r *Resolver) tags(ctx context.Context) ([]Tag, error) {
	stored, err := r.Store.Tags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Tag, len(stored))
	for i, g := range stored {
		out[i] = Tag{Name: g.Name, Color: g.Color, Tasks: g.Tasks}
	}
	return out, nil
}

// setTags replaces task id's tags, written at once (no command), and
// answers the task as it then is.
func (r *Resolver) setTags(ctx context.Context, id ID, tags []string) (*TaskSummary, error) {
	if id <= 0 {
		return nil, ErrBadID
	}
	_, err := r.Store.SetTaskTags(ctx, int64(id), tags)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return nil, ErrNoTask
	case errors.Is(err, store.ErrTaskArchived):
		return nil, ErrDescriptionArchived
	case err != nil:
		return nil, err
	}
	v, err := r.Store.TaskView(ctx, int64(id))
	if err != nil {
		return nil, err
	}
	s, err := Summary(v)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// updateTag renames and recolours tag name (a nil colour keeps the
// stored one) and answers it.
func (r *Resolver) updateTag(ctx context.Context, name, newName string, color *string) (*Tag, error) {
	g, err := r.Store.UpdateTag(ctx, name, store.TagEdit{Name: newName, Color: color})
	if err != nil {
		return nil, err
	}
	return &Tag{Name: g.Name, Color: g.Color, Tasks: g.Tasks}, nil
}
