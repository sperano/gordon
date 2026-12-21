package graph

import (
	"context"
	"slices"
)

// taskBuilds answers Task.builds: the builds of the merge commits of the
// pull requests of the task id, oldest first.
func (r *Resolver) taskBuilds(ctx context.Context, id int64) ([]Build, error) {
	links, err := r.Store.TaskPullRequests(ctx, id)
	if err != nil {
		return nil, err
	}
	var shas []string
	for _, l := range links {
		if l.MergeSHA != "" && !slices.Contains(shas, l.MergeSHA) {
			shas = append(shas, l.MergeSHA)
		}
	}
	out := []Build{}
	if len(shas) == 0 {
		return out, nil
	}
	builds, err := r.Store.BuildsOfCommits(ctx, shas)
	if err != nil {
		return nil, err
	}
	for _, b := range builds {
		out = append(out, *buildOf(b))
	}
	return out, nil
}
