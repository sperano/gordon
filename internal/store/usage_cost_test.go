package store_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// usageStream stores a stream of run name of task (0: a build) created
// at the minutes of usage day 0.
func usageStream(t *testing.T, dbURL, uid, name string, task int64, minutes int) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, task_key, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`, uid, name, task, usageDay(0, minutes))
}

// TestUsageReportCostsAttributeEachStreamOnce: a stream belongs to the
// end of the generation of the latest start before its creation (a
// follower that came after the end included), never to a later
// generation of the same run; a stream with no start before it, another
// task's stream and a build stream of the same run name belong to none;
// a generation with no end before the run's next start has none, never
// the next generation's end; a generation with no stream has none; a merged task gets the streams of
// its runs that ended until its first merge, not after.
func TestUsageReportCostsAttributeEachStreamOnce(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	task := usageTask(t, dbURL, "gordon", "do", "done", usageDay(0, 0), false)
	other := usageTask(t, dbURL, "puckdb", "do", "review", usageDay(0, 0), false)
	e := func(task int64, kind, author, detail, ref string, minutes int) {
		usageEntry(t, dbURL, task, kind, author, detail, ref, usageDay(0, minutes), false)
	}
	e(task, "run_event", "claude-opus", "started", "run-a", 10)
	e(task, "run_event", "claude-opus", "failed", "run-a", 20)
	e(task, "run_event", "claude-opus", "started", "run-a", 30)
	e(task, "run_event", "claude-opus", "succeeded", "run-a", 50)
	e(task, "pr_event", "eric", "merged", "", 60)
	e(task, "run_event", "claude-opus", "started", "run-b", 70)
	e(task, "run_event", "claude-opus", "succeeded", "run-b", 80)
	e(task, "run_event", "claude-opus", "started", "run-e", 90) // never ended
	e(task, "run_event", "claude-opus", "started", "run-e", 100)
	e(task, "run_event", "claude-opus", "succeeded", "run-e", 110)
	e(other, "run_event", "codex", "failed", "run-c", 5)
	usageStream(t, dbURL, "a0", "run-a", task, 5)   // before any start: none
	usageStream(t, dbURL, "a1", "run-a", task, 11)  // the first generation
	usageStream(t, dbURL, "a2", "run-a", task, 25)  // followed after it ended: still the first
	usageStream(t, dbURL, "a3", "run-a", task, 31)  // the second
	usageStream(t, dbURL, "b1", "run-b", task, 71)  // after the merge
	usageStream(t, dbURL, "e1", "run-e", task, 91)  // its generation never ended: none
	usageStream(t, dbURL, "e2", "run-e", task, 101) // the generation that ended
	usageStream(t, dbURL, "c0", "run-a", other, 31)
	usageStream(t, dbURL, "d0", "run-a", 0, 31)
	storetest.Exec(t, dbURL, `INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES ('a1', 'x1', '{"id":"x1"}')`)
	storetest.Exec(t, dbURL, `UPDATE run_streams SET run = '{"runner":"claude-code","title":"t"}' WHERE task_uid = 'a1'`)
	insertUsage(t, dbURL, "a1", "x1", 1, `{"scope":"session","costUSD":"0.5"}`)
	insertUsage(t, dbURL, "a3", "x3", 1, `{"scope":"step","costUSD":"0.25"}`)

	got, err := workerStore(t, owner, dbURL).UsageReport(ctx,
		store.UsageWindow{Since: usageSince, Until: usageUntil, MaxEntryRows: 20})
	if err != nil {
		t.Fatal(err)
	}
	gens := []store.UsageGeneration{
		{Project: "gordon", Variant: "claude-opus", Outcome: "failed", TaskUIDs: []string{"a1", "a2"}},
		{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"a3"}},
		{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"b1"}},
		{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"e2"}},
		{Project: "puckdb", Variant: "codex", Outcome: "failed"},
	}
	if !reflect.DeepEqual(got.Costs.Generations, gens) {
		t.Fatalf("generations = %+v, want %+v", got.Costs.Generations, gens)
	}
	merged := []store.UsageMergedStreams{{Project: "gordon", TaskID: task, TaskUIDs: []string{"a1", "a2", "a3"}}}
	if !reflect.DeepEqual(got.Costs.Merged, merged) {
		t.Fatalf("merged = %+v, want %+v", got.Costs.Merged, merged)
	}
	// The Run cut to its runner, the attempts without their bodies.
	if s := streamSummary(got.Costs.Streams); !reflect.DeepEqual(s,
		[]string{`a1:run-a:{"runner" : "claude-code"}:x1=`, "a2:run-a:", "a3:run-a:", "b1:run-b:", "e2:run-e:"}) {
		t.Fatalf("streams = %q", s)
	}
	usage := []store.AttemptUsage{
		{TaskUID: "a1", Attempt: "x1", Session: json.RawMessage(`{"scope":"session","costUSD":"0.5"}`)},
		{TaskUID: "a3", Attempt: "x3", Steps: 1, StepsPriced: 1, StepCost: "0.25"},
	}
	if !reflect.DeepEqual(got.Costs.Usage, usage) {
		t.Fatalf("usage = %+v, want %+v", got.Costs.Usage, usage)
	}
}

// TestUsageReportCostsFollowTheProjectFilter: another project's
// generations and merged tasks are not read.
func TestUsageReportCostsFollowTheProjectFilter(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	task := usageTask(t, dbURL, "gordon", "do", "done", usageDay(0, 0), false)
	usageEntry(t, dbURL, task, "run_event", "codex", "started", "run-a", usageDay(0, 1), false)
	usageEntry(t, dbURL, task, "run_event", "codex", "succeeded", "run-a", usageDay(0, 2), false)
	usageEntry(t, dbURL, task, "pr_event", "eric", "merged", "", usageDay(0, 3), false)
	usageStream(t, dbURL, "a1", "run-a", task, 1)
	got, err := workerStore(t, owner, dbURL).UsageReport(ctx,
		store.UsageWindow{Since: usageSince, Until: usageUntil, Project: "puckdb", MaxEntryRows: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Costs.Generations) != 0 || len(got.Costs.Merged) != 0 || len(got.Costs.Streams) != 0 ||
		len(got.Costs.Usage) != 0 {
		t.Fatalf("puckdb costs = %+v", got.Costs)
	}
}
