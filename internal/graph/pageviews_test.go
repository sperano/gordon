package graph_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/pageview"
)

// pageViewNow is the clock of the page view tests: late evening in Los
// Angeles, the next day in UTC.
var pageViewNow = time.Date(2026, 6, 2, 3, 30, 0, 0, time.UTC)

func pageViewResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Now: func() time.Time { return pageViewNow }}
}

func recordPageView(route string) string {
	return fmt.Sprintf(`mutation { recordPageView(route: %q) }`, route)
}

// TestRecordPageViewCountsTheRoute: the web app's view of a route
// pattern is counted on the clock's UTC day.
func TestRecordPageViewCountsTheRoute(t *testing.T) {
	s := &graphtest.Store{}
	r := pageViewResolver(s)
	for _, route := range []string{"/tasks/:id/graph", "/inbox"} {
		wantData(t, runCaller(t, r, browser, recordPageView(route)), `{"recordPageView":true}`)
	}
	want := []graphtest.PageView{{Route: "/tasks/:id/graph", Day: "2026-06-02"}, {Route: "/inbox", Day: "2026-06-02"}}
	if !reflect.DeepEqual(s.PageViews, want) {
		t.Fatalf("page views = %+v, want %+v", s.PageViews, want)
	}
}

// TestRecordPageViewRefusesUnknownRoutes: a path with an id, a query or
// a page the app does not have, and an oversized route, are refused
// with their reason and nothing is stored.
func TestRecordPageViewRefusesUnknownRoutes(t *testing.T) {
	s := &graphtest.Store{}
	r := pageViewResolver(s)
	for _, route := range []string{"/tasks/42/graph", "/board/gordon", "/search?q=x", "/admin", ""} {
		wantError(t, runCaller(t, r, browser, recordPageView(route)), graph.ErrUnknownRoute.Error(), "null")
	}
	long := "/tasks/:id/" + strings.Repeat("x", pageview.MaxRouteBytes)
	wantError(t, runCaller(t, r, browser, recordPageView(long)), graph.ErrRouteTooLong.Error(), "null")
	if len(s.PageViews) != 0 || s.Reads["RecordPageView"] != 0 {
		t.Fatalf("a refused route was stored: %+v", s.PageViews)
	}
}

// TestRecordPageViewIsTheWebAppsAlone: a token caller and a request no
// authentication ran for are refused, and nothing is stored.
func TestRecordPageViewIsTheWebAppsAlone(t *testing.T) {
	s := &graphtest.Store{}
	r := pageViewResolver(s)
	for _, c := range []graph.Caller{native, {}} {
		wantError(t, runCaller(t, r, c, recordPageView("/inbox")), graph.ErrForwardAuthOnly.Error(), "null")
	}
	if len(s.PageViews) != 0 {
		t.Fatalf("an unauthenticated view was stored: %+v", s.PageViews)
	}
}
