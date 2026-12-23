// Package pageview names the web app's pages a page view is counted
// under: route patterns (/tasks/:id/graph), never a task id, a project
// name or a query, so the daily counts (store.RecordPageView) hold a
// fixed set of keys.
package pageview

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// routesJSON is Routes as the web app's tests read them
// (web/src/lib/route.test.ts), one file both sides check against.
//
//go:embed routes.json
var routesJSON []byte

// Routes are the web app's route patterns (web/src/lib/route.ts
// patternOf), sorted: the only routes a page view is counted under.
var Routes = mustRoutes(routesJSON)

// mustRoutes is the routes of b, a JSON array of strings; it panics on
// anything else, a build mistake TestMustRoutes (pageview_test.go)
// catches.
func mustRoutes(b []byte) []string {
	var out []string
	if err := json.Unmarshal(b, &out); err != nil {
		panic("pageview: routes.json: " + err.Error())
	}
	return out
}

// MaxRouteBytes bounds a route: longer than every pattern of Routes, so
// a longer one is refused before it is looked up.
const MaxRouteBytes = 64

// RetentionDays is how many UTC days of counts are kept, today's
// included: more than usage_report's longest window (365 days), so the
// report never reads a pruned day.
const RetentionDays = 400

// The refusals of a route.
var (
	ErrRouteTooLong = fmt.Errorf("route must be at most %d bytes", MaxRouteBytes)
	ErrUnknownRoute = errors.New("unknown route: not a page of the web app")
)

// Check refuses route unless it is one of Routes: ErrRouteTooLong past
// MaxRouteBytes, ErrUnknownRoute otherwise.
func Check(route string) error {
	if len(route) > MaxRouteBytes {
		return ErrRouteTooLong
	}
	if !slices.Contains(Routes, route) {
		return ErrUnknownRoute
	}
	return nil
}
