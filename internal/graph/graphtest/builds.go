package graphtest

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/store"
)

// The image build reads, over Builds and Builders (set them before
// sharing the store, or under Lock), answering as internal/store does.

// BuildsView implements graph.Store: the active Builds oldest first
// (created_at, then id), each key's perKey latest finished ones by key
// then newest first, Builders, and the BuildNodes of the builds it
// holds.
func (s *Store) BuildsView(_ context.Context, perKey int) (store.BuildsView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("BuildsView"); err != nil {
		return store.BuildsView{}, err
	}
	v := store.BuildsView{Builders: slices.Clone(s.Builders)}
	var finished []store.ImageBuild
	for _, b := range s.Builds {
		if b.State.Finished() {
			finished = append(finished, b)
		} else {
			v.Active = append(v.Active, b)
		}
	}
	slices.SortFunc(v.Active, func(a, b store.ImageBuild) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	slices.SortFunc(finished, func(a, b store.ImageBuild) int {
		return cmp.Or(cmp.Compare(a.Image, b.Image), cmp.Compare(a.Environment, b.Environment),
			finishedAt(b).Compare(finishedAt(a)), strings.Compare(b.ID, a.ID))
	})
	n := 0
	for i, b := range finished {
		if i > 0 && (b.Image != finished[i-1].Image || b.Environment != finished[i-1].Environment) {
			n = 0
		}
		if n < perKey {
			v.Finished = append(v.Finished, b)
		}
		n++
	}
	v.Nodes = map[string]string{}
	for _, b := range slices.Concat(v.Active, v.Finished) {
		if node, ok := s.BuildNodes[b.TaskName]; ok && b.TaskName != "" {
			v.Nodes[b.TaskName] = node
		}
	}
	return v, nil
}

// finishedAt is b's finish, the zero time (last, newest first) for none.
func finishedAt(b store.ImageBuild) time.Time {
	if b.FinishedAt == nil {
		return time.Time{}
	}
	return *b.FinishedAt
}

// ImageBuild implements graph.Store: the build with id, else the oldest
// that merged it; store.ErrBuildNotFound without one.
func (s *Store) ImageBuild(_ context.Context, id string) (store.ImageBuild, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("ImageBuild"); err != nil {
		return store.ImageBuild{}, err
	}
	for _, b := range s.Builds {
		if b.ID == id {
			return b, nil
		}
	}
	var merging []store.ImageBuild
	for _, b := range s.Builds {
		if slices.Contains(b.MergedIDs, id) {
			merging = append(merging, b)
		}
	}
	if len(merging) == 0 {
		return store.ImageBuild{}, fmt.Errorf("%w: %s", store.ErrBuildNotFound, id)
	}
	return slices.MinFunc(merging, func(a, b store.ImageBuild) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
	}), nil
}

// BuildsOfCommits implements graph.Store: the Builds of one of shas, or
// that merged a branch-head request of one, in Builds' order.
func (s *Store) BuildsOfCommits(_ context.Context, shas []string) ([]store.ImageBuild, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("BuildsOfCommits"); err != nil {
		return nil, err
	}
	out := []store.ImageBuild{}
	for _, b := range s.Builds {
		if ofCommits(b, shas) {
			out = append(out, b)
		}
	}
	return out, nil
}

// BuildsByTask is store.Store.BuildsByTask over Builds.
func (s *Store) BuildsByTask(_ context.Context, names []string) (map[string]store.ImageBuild, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("BuildsByTask"); err != nil {
		return nil, err
	}
	out := map[string]store.ImageBuild{}
	for _, b := range s.Builds {
		if b.TaskName != "" && slices.Contains(names, b.TaskName) {
			out[b.TaskName] = b
		}
	}
	return out, nil
}

func ofCommits(b store.ImageBuild, shas []string) bool {
	for _, sha := range shas {
		if b.SHA == sha {
			return true
		}
		for _, p := range buildrequest.HeadIDPrefixes(sha) {
			if slices.ContainsFunc(b.MergedIDs, func(id string) bool { return strings.HasPrefix(id, p) }) {
				return true
			}
		}
	}
	return false
}
