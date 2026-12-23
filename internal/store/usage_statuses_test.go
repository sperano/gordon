package store_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// usageStatus moves task to status through the trigger, then dates the
// change it recorded at.
func usageStatus(t *testing.T, dbURL string, task int64, status string, at time.Time) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, task, status)
	storetest.Exec(t, dbURL, `UPDATE task_status_changes SET at = $2
		WHERE id = (SELECT max(id) FROM task_status_changes WHERE task_id = $1)`, task, at)
}

// usageStatusFixture records tasks going through statuses around the
// window and answers the worker's store.
func usageStatusFixture(t *testing.T) *store.Store {
	owner, dbURL := storetest.Open(t)
	// Every status once, running left and re-entered: two periods.
	a := usageTask(t, dbURL, "gordon", "do", "backlog", usageDay(0, 0), false)
	usageStatus(t, dbURL, a, "queued", usageDay(0, 10))
	usageStatus(t, dbURL, a, "running", usageDay(0, 30))
	usageStatus(t, dbURL, a, "waiting_on_you", usageDay(0, 90))
	usageStatus(t, dbURL, a, "running", usageDay(1, 0))
	usageStatus(t, dbURL, a, "review", usageDay(1, 60))
	usageStatus(t, dbURL, a, "done", usageDay(2, 0)) // closed: not in its status now
	// Still waiting on the owner: an open period, aged, not ended.
	b := usageTask(t, dbURL, "gordon", "do", "backlog", usageDay(0, 0), false)
	usageStatus(t, dbURL, b, "running", usageDay(0, 20))
	usageStatus(t, dbURL, b, "waiting_on_you", usageDay(0, 50))
	// The bounds: backlog left before the window, queued left at its
	// start (counted), running left at its end (not counted).
	c := usageTask(t, dbURL, "gordon", "do", "backlog", usageDay(-2, 0), false)
	usageStatus(t, dbURL, c, "queued", usageDay(-1, 0))
	usageStatus(t, dbURL, c, "running", usageSince)
	usageStatus(t, dbURL, c, "waiting_on_you", usageUntil)
	// Neither a deleted task nor a chat counts as in its status.
	usageTask(t, dbURL, "gordon", "do", "waiting_on_you", usageDay(-5, 0), true)
	var chat int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, origin, created_at)
		VALUES ('gordon', 'gordon chat', 'ask', 'running', 'project-chat', $1) RETURNING id`,
		[]any{usageDay(1, 0)}, &chat)
	// Tasks older than the history: their review periods began unrecorded.
	d := usageTask(t, dbURL, "puckdb", "do", "review", usageDay(-10, 0), false)
	e := usageTask(t, dbURL, "puckdb", "do", "review", usageDay(-10, 0), false)
	storetest.Exec(t, dbURL, `DELETE FROM task_status_changes WHERE task_id IN ($1, $2)`, d, e)
	usageStatus(t, dbURL, d, "running", usageDay(5, 0))
	// Recorded review periods beside them: f's ended an hour in, g has
	// been in review a day at the window's end.
	f := usageTask(t, dbURL, "puckdb", "do", "review", usageDay(2, 0), false)
	usageStatus(t, dbURL, f, "done", usageDay(2, 60))
	usageTask(t, dbURL, "puckdb", "do", "review", usageDay(29, 0), false)
	// Won't do closes a task as done does: not in its status now.
	h := usageTask(t, dbURL, "gordon", "do", "waiting_on_you", usageDay(-3, 0), false)
	usageStatus(t, dbURL, h, "wont_do", usageDay(-2, 0))
	return workerStore(t, owner, dbURL)
}

// TestUsageReportStatuses: each period that ended in the window, timed
// from the change that entered it, by the status it left (a status
// re-entered counts twice); the open tasks in a status now, aged at the
// window's end, neither done nor won't do; a period whose start is
// unrecorded counts without a duration or age, and the percentiles are
// over the known ones.
func TestUsageReportStatuses(t *testing.T) {
	ws := usageStatusFixture(t)
	got, err := ws.UsageReport(ctx, store.UsageWindow{Since: usageSince, Until: usageUntil, MaxEntryRows: 20})
	if err != nil {
		t.Fatal(err)
	}
	const day = 86400
	// Ordered by project and status name.
	want := []store.UsageStatusCount{
		// a 600 s, b 1200 s: the 90th percentile 600 + 0.9 × 600.
		{Project: "gordon", Status: "backlog", Ended: 2, MedianSeconds: seconds(900), P90Seconds: seconds(1140)},
		// a 1200 s, c a day (left at the window's start).
		{Project: "gordon", Status: "queued", Ended: 2, MedianSeconds: seconds(43800), P90Seconds: seconds(77880)},
		{Project: "gordon", Status: "review", Ended: 1, MedianSeconds: seconds(23 * 3600),
			P90Seconds: seconds(23 * 3600)},
		// b 1800 s, a 3600 s twice; c's period ended at the window's end.
		{Project: "gordon", Status: "running", Ended: 3, MedianSeconds: seconds(3600), P90Seconds: seconds(3600)},
		// a waited 22.5 hours; b has waited 30 days less 50 minutes, c
		// entered at the window's end.
		{Project: "gordon", Status: "waiting_on_you", Ended: 1, MedianSeconds: seconds(81000),
			P90Seconds: seconds(81000), Current: 2, MedianAgeSeconds: seconds((30*day - 3000) / 2)},
		// d's period has no recorded start, nor e's age: f's hour and
		// g's day alone are timed.
		{Project: "puckdb", Status: "review", Ended: 2, MedianSeconds: seconds(3600), P90Seconds: seconds(3600),
			Current: 2, MedianAgeSeconds: seconds(day)},
		{Project: "puckdb", Status: "running", Current: 1, MedianAgeSeconds: seconds(25 * day)},
	}
	if !reflect.DeepEqual(got.Statuses, want) {
		t.Fatalf("Statuses =\n%s\nwant\n%s", statusRows(got.Statuses), statusRows(want))
	}
	got, err = ws.UsageReport(ctx, store.UsageWindow{Since: usageSince, Until: usageUntil, Project: "puckdb",
		MaxEntryRows: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Statuses, want[5:]) {
		t.Fatalf("puckdb Statuses =\n%s\nwant\n%s", statusRows(got.Statuses), statusRows(want[5:]))
	}
}

// statusRows renders rows with their percentiles' values, not pointers.
func statusRows(rows []store.UsageStatusCount) string {
	v := func(p *float64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	var out string
	for _, r := range rows {
		out += fmt.Sprintf("%s/%s ended %d median %v p90 %v current %d age %v\n", r.Project, r.Status, r.Ended,
			v(r.MedianSeconds), v(r.P90Seconds), r.Current, v(r.MedianAgeSeconds))
	}
	return out
}
