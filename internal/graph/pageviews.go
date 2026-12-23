package graph

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/pageview"
)

// The refusals of a page view's route, the caller's own mistakes.
var (
	ErrRouteTooLong = pageview.ErrRouteTooLong
	ErrUnknownRoute = pageview.ErrUnknownRoute
)

// pageViewStore is the page views' part of Store.
type pageViewStore interface {
	// RecordPageView counts one view of a route on a time's UTC day
	// (store.Store.RecordPageView).
	RecordPageView(ctx context.Context, route string, at time.Time) error
}

// recordPageView counts a view of route now, once pageview.Check takes it.
func (r *Resolver) recordPageView(ctx context.Context, route string) (bool, error) {
	if err := pageview.Check(route); err != nil {
		return false, err
	}
	if err := r.Store.RecordPageView(ctx, route, r.now()); err != nil {
		return false, err
	}
	return true, nil
}
