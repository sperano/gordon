package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

var (
	usageSince = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	usageUntil = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
)

// usageDay is a time in the usage window, days and minutes after its start.
func usageDay(days, minutes int) time.Time {
	return usageSince.Add(time.Duration(days)*24*time.Hour + time.Duration(minutes)*time.Minute)
}

func usageTask(t *testing.T, dbURL, project, mode, status string, created time.Time, deleted bool) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, created_at, deleted_at)
		VALUES ($1, 'Secret title', $2, $3, $4, CASE WHEN $5 THEN $4::timestamptz END) RETURNING id`,
		[]any{project, mode, status, created, deleted}, &id)
	return id
}

// usageEntry records an entry of task at; historical marks the retired
// import's.
func usageEntry(t *testing.T, dbURL string, task int64, kind, author, detail, ref string, at time.Time,
	historical bool) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, ref, body, at,
		historical) VALUES ($1, 'gordon', $2, $3, $4, $5, 'secret body', $6, $7)`,
		task, kind, author, detail, ref, at, historical)
}

// usageFixture records two projects' tasks and entries around the
// window and answers the worker's store and its two merged tasks.
func usageFixture(t *testing.T) (ws *store.Store, merged, second int64) {
	owner, dbURL := storetest.Open(t)
	merged = usageTask(t, dbURL, "gordon", "do", "done", usageDay(0, 0), false)
	usageTask(t, dbURL, "gordon", "ask", "backlog", usageDay(1, 0), true)
	second = usageTask(t, dbURL, "gordon", "do", "done", usageDay(2, 0), false)
	usageTask(t, dbURL, "gordon", "do", "done", usageSince.Add(-time.Minute), false) // before the window
	usageTask(t, dbURL, "gordon", "do", "done", usageUntil, false)                   // after it
	old := usageTask(t, dbURL, "puckdb", "do", "review", usageDay(-10, 0), false)

	e := func(task int64, kind, author, detail, ref string, at time.Time) {
		usageEntry(t, dbURL, task, kind, author, detail, ref, at, false)
	}
	e(merged, "task_created", "", "Secret title", "", usageDay(0, 0))
	e(merged, "owner_message", "eric", "ask", "", usageDay(0, 5))
	e(merged, "owner_message", "eric", "ask", "", usageDay(0, 6))
	// A run that ran 10 minutes, restarted and ran 20 more under the same name.
	e(merged, "run_event", "claude-opus", "queued", "run-a", usageDay(0, 9))
	e(merged, "run_event", "claude-opus", "started", "run-a", usageDay(0, 10))
	e(merged, "run_event", "claude-opus", "failed", "run-a", usageDay(0, 20))
	e(merged, "run_event", "claude-opus", "started", "run-a", usageDay(0, 30))
	e(merged, "run_event", "claude-opus", "succeeded", "run-a", usageDay(0, 50))
	e(merged, "review_verdict", "bot", "blocking", "", usageDay(0, 60))
	e(merged, "review_verdict", "bot", "approve", "", usageDay(0, 70))
	e(merged, "pr_event", "eric", "merged", "", usageDay(0, 120))
	e(merged, "pr_event", "eric", "merged", "", usageDay(3, 0))                   // a second PR: the first merge counts
	e(merged, "owner_message", "eric", "ask", "", usageDay(3, 1))                 // after the merge: not counted for it
	usageEntry(t, dbURL, merged, "comment", "eric", "", "", usageDay(0, 7), true) // historical
	// A second merged task, after one run of 10 minutes; its second run
	// (50 minutes) ends after the merge. With run-a's 20 minutes, three
	// claude-opus successes.
	e(second, "owner_message", "eric", "ask", "", usageDay(2, 1))
	e(second, "run_event", "claude-opus", "started", "run-d", usageDay(2, 0))
	e(second, "run_event", "claude-opus", "succeeded", "run-d", usageDay(2, 10))
	e(second, "pr_event", "eric", "merged", "", usageDay(2, 60))
	e(second, "run_event", "claude-opus", "started", "run-e", usageDay(2, 100))
	e(second, "run_event", "claude-opus", "succeeded", "run-e", usageDay(2, 150))
	// puckdb: a run started before the window, one with no start event,
	// a merge before the window and an entry after it.
	e(old, "run_event", "codex", "started", "run-b", usageDay(-1, 0))
	e(old, "run_event", "codex", "succeeded", "run-b", usageDay(0, 0))
	e(old, "run_event", "codex", "failed", "run-c", usageDay(1, 0))
	// run-b's next generation stopped without starting: not timed from
	// the previous generation's start.
	e(old, "run_event", "codex", "stopped", "run-b", usageDay(2, 0))
	e(old, "pr_event", "eric", "merged", "", usageDay(-2, 0))
	e(old, "notice", "gordon", "ask-stalled", "", usageUntil)
	// Page views: the window covers the UTC days after Since's up to
	// Until's included, so June 1 and July 2 fall outside.
	for _, v := range []struct {
		route, day string
		views      int
	}{{"/board", "2026-06-01", 5}, {"/board", "2026-06-02", 2}, {"/board", "2026-07-01", 1},
		{"/tasks/:id", "2026-06-15", 4}, {"/help", "2026-07-02", 9}} {
		storetest.Exec(t, dbURL, `INSERT INTO page_views (route, day, views) VALUES ($1, $2::date, $3)`,
			v.route, v.day, v.views)
	}
	return workerStore(t, owner, dbURL), merged, second
}

// TestUsageReport: tasks created in the window by status now (deleted
// apart), entries in it by count (the historical one and a created
// task's title left out), each run end with the latest start since its
// previous end, their median and interpolated 90th percentile, and the
// tasks first merged in it with the medians of what led there, and the
// page views of its days by route.
func TestUsageReport(t *testing.T) {
	ws, merged, second := usageFixture(t)
	got, err := ws.UsageReport(ctx, store.UsageWindow{Since: usageSince, Until: usageUntil, MaxEntryRows: 20})
	if err != nil {
		t.Fatal(err)
	}
	want := store.UsageReport{
		Tasks: []store.UsageTaskCount{{Project: "gordon", Mode: "ask", Status: store.UsageDeleted, Count: 1},
			{Project: "gordon", Mode: "do", Status: "done", Count: 2}},
		Entries: []store.UsageEntryCount{
			{Project: "gordon", Kind: "owner_message", Detail: "ask", Count: 4},
			{Project: "gordon", Kind: "run_event", Detail: "started", Count: 4},
			{Project: "gordon", Kind: "pr_event", Detail: "merged", Count: 3},
			{Project: "gordon", Kind: "run_event", Detail: "succeeded", Count: 3},
			{Project: "gordon", Kind: "review_verdict", Detail: "approve", Count: 1},
			{Project: "gordon", Kind: "review_verdict", Detail: "blocking", Count: 1},
			{Project: "gordon", Kind: "run_event", Detail: "failed", Count: 1},
			{Project: "gordon", Kind: "run_event", Detail: "queued", Count: 1},
			{Project: "gordon", Kind: "task_created", Detail: "", Count: 1},
			{Project: "puckdb", Kind: "run_event", Detail: "failed", Count: 1},
			{Project: "puckdb", Kind: "run_event", Detail: "stopped", Count: 1},
			{Project: "puckdb", Kind: "run_event", Detail: "succeeded", Count: 1},
		},
		Runs: []store.UsageRunCount{
			{Project: "gordon", Variant: "claude-opus", Outcome: "failed", Count: 1, MedianSeconds: seconds(600),
				P90Seconds: seconds(600)},
			// 600, 1200 and 3000 s: the 90th percentile 1200 + 0.8 × 1800.
			{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", Count: 3, MedianSeconds: seconds(1200),
				P90Seconds: seconds(2640)},
			{Project: "puckdb", Variant: "codex", Outcome: "failed", Count: 1},
			{Project: "puckdb", Variant: "codex", Outcome: "stopped", Count: 1},
			{Project: "puckdb", Variant: "codex", Outcome: "succeeded", Count: 1, MedianSeconds: seconds(86400),
				P90Seconds: seconds(86400)},
		},
		// The medians of two merged tasks: 7200 and 3600 s, 2 and 1 runs,
		// 2 and 0 verdicts, 2 and 1 owner messages.
		Merges: []store.UsageMergeCount{{Project: "gordon", Merged: 2, MedianSecondsToMerge: 5400, MedianRuns: 1.5,
			MedianReviews: 1, MedianOwnerMessages: 1.5, WithBlocking: 1}},
		// The open task, in review since its creation 40 days before
		// the window's end; the closed and deleted ones are not in their
		// status (TestUsageReportStatuses has the periods).
		Statuses: []store.UsageStatusCount{{Project: "puckdb", Status: "review", Current: 1,
			MedianAgeSeconds: seconds(40 * 86400)}},
		// The most viewed first: 4 views, then 2 + 1.
		PageViews: []store.UsagePageViewCount{{Route: "/tasks/:id", Views: 4}, {Route: "/board", Views: 3}},
		// Each run end and merged task, none with a stream held.
		Costs: store.UsageCosts{
			Generations: []store.UsageGeneration{
				{Project: "gordon", Variant: "claude-opus", Outcome: "failed"},
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded"},
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded"},
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded"},
				{Project: "puckdb", Variant: "codex", Outcome: "failed"},
				{Project: "puckdb", Variant: "codex", Outcome: "stopped"},
				{Project: "puckdb", Variant: "codex", Outcome: "succeeded"},
			},
			Merged:  []store.UsageMergedStreams{{Project: "gordon", TaskID: merged}, {Project: "gordon", TaskID: second}},
			Streams: []store.RunStreamView{},
			Usage:   []store.AttemptUsage{},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UsageReport =\n%+v\nwant\n%+v", got, want)
	}
}

func seconds(v float64) *float64 { return &v }

// TestUsageReportFiltersAndCaps: a project filter keeps that project's
// rows only (no page views: they are on no project), and more entry groups than MaxEntryRows keep the largest
// and say the list was cut; exactly MaxEntryRows groups are not cut.
func TestUsageReportFiltersAndCaps(t *testing.T) {
	ws, _, _ := usageFixture(t)
	got, err := ws.UsageReport(ctx, store.UsageWindow{Since: usageSince, Until: usageUntil, Project: "puckdb",
		MaxEntryRows: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 0 || len(got.Merges) != 0 || got.PageViews != nil || got.EntriesTruncated || len(got.Entries) != 3 ||
		len(got.Runs) != 3 || got.Runs[0].Project != "puckdb" || got.Runs[2].Project != "puckdb" {
		t.Fatalf("puckdb UsageReport = %+v", got)
	}
	got, err = ws.UsageReport(ctx, store.UsageWindow{Since: usageSince, Until: usageUntil, MaxEntryRows: 2})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.UsageEntryCount{{Project: "gordon", Kind: "owner_message", Detail: "ask", Count: 4},
		{Project: "gordon", Kind: "run_event", Detail: "started", Count: 4}}
	if !got.EntriesTruncated || !reflect.DeepEqual(got.Entries, want) {
		t.Fatalf("capped entries = %+v (truncated %v), want %+v cut", got.Entries, got.EntriesTruncated, want)
	}
}
