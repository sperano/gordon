package store_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/pageview"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// pageViewRow is a page_views row, its day as text.
type pageViewRow struct {
	Route string `json:"route"`
	Day   string `json:"day"`
	Views int    `json:"views"`
}

// pageViewRows are every page_views row, by route and day.
func pageViewRows(t *testing.T, dbURL string) []pageViewRow {
	t.Helper()
	var raw string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(json_agg(json_build_object('route', route, 'day', day::text,
		'views', views) ORDER BY route, day)::text, '[]') FROM page_views`, nil, &raw)
	var rows []pageViewRow
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

// pageViewStores are the web and the worker roles' stores on one
// database, and its URL.
func pageViewStores(t *testing.T) (web, worker *store.Store, dbURL string) {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	workerName, webName := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: workerName, Web: webName}); err != nil {
		t.Fatal(err)
	}
	open := func(name string) *store.Store {
		s, err := store.Open(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	return open(webName), open(workerName), dbURL
}

// TestRecordPageViewCountsByUTCDay: the web role counts each view on
// its UTC day, one row per route and day; an evening in Los Angeles is
// the next UTC day.
func TestRecordPageViewCountsByUTCDay(t *testing.T) {
	web, _, dbURL := pageViewStores(t)
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		route string
		at    time.Time
	}{
		{"/tasks/:id", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
		{"/tasks/:id", time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)},
		{"/tasks/:id", time.Date(2026, 6, 1, 23, 59, 59, 0, time.UTC)},
		{"/tasks/:id", time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)},
		{"/board", time.Date(2026, 6, 1, 20, 0, 0, 0, la)}, // 03:00 UTC on June 2
	} {
		if err := web.RecordPageView(ctx, v.route, v.at); err != nil {
			t.Fatalf("RecordPageView(%s, %s): %v", v.route, v.at, err)
		}
	}
	want := []pageViewRow{{"/board", "2026-06-02", 1}, {"/tasks/:id", "2026-06-01", 3},
		{"/tasks/:id", "2026-06-02", 1}}
	if got := pageViewRows(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("page views = %+v, want %+v", got, want)
	}
}

// TestPrunePageViewsKeepsTheRetention: the worker deletes the days past
// pageview.RetentionDays before now's UTC day, now's day the first kept.
func TestPrunePageViewsKeepsTheRetention(t *testing.T) {
	_, worker, dbURL := pageViewStores(t)
	now := time.Date(2026, 7, 1, 23, 0, 0, 0, time.UTC)
	today := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	kept := today.AddDate(0, 0, 1-pageview.RetentionDays).Format(time.DateOnly)
	gone := today.AddDate(0, 0, -pageview.RetentionDays).Format(time.DateOnly)
	older := today.AddDate(0, 0, -pageview.RetentionDays-30).Format(time.DateOnly)
	for _, day := range []string{older, gone, kept, "2026-07-01"} {
		storetest.Exec(t, dbURL, `INSERT INTO page_views (route, day, views) VALUES ('/help', $1::date, 1)`, day)
	}
	n, err := worker.PrunePageViews(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []pageViewRow{{"/help", kept, 1}, {"/help", "2026-07-01", 1}}
	if got := pageViewRows(t, dbURL); n != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("pruned %d, left %+v; want 2 pruned, %+v left", n, got, want)
	}
}
