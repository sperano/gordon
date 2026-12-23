package graphtest

import (
	"context"
	"errors"
	"time"

	"github.com/sperano/gordon/internal/pageview"
)

// errPageViewCheck is page_views' check refusing a route.
var errPageViewCheck = errors.New("page_views: route violates its check")

// PageView is a view RecordPageView counted: its route and UTC day.
type PageView struct {
	Route string
	Day   string
}

// RecordPageView implements graph.Store as store.Store.RecordPageView
// does: one view of route on at's UTC day; like page_views' check, it
// refuses an empty route or one past pageview.MaxRouteBytes (the
// resolver checks the rest).
func (s *Store) RecordPageView(_ context.Context, route string, at time.Time) error {
	s.Lock()
	defer s.Unlock()
	if err := s.read("RecordPageView"); err != nil {
		return err
	}
	if route == "" || len(route) > pageview.MaxRouteBytes {
		return errPageViewCheck
	}
	s.PageViews = append(s.PageViews, PageView{Route: route, Day: at.UTC().Format(time.DateOnly)})
	return nil
}
