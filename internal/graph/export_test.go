package graph

import "context"

// WatchBuilds is the builds subscription's resolver, for tests that
// read its answers without a transport between.
func (r *Resolver) WatchBuilds(ctx context.Context) (<-chan *Builds, error) {
	return r.watchBuilds(ctx)
}
