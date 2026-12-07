package store_test

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// insertUsage stores a usage event of stream uid's attempt with usage as
// its payload (Lucarne's Usage JSON).
func insertUsage(t *testing.T, dbURL, uid, attempt string, n int, usage string) {
	t.Helper()
	insertEvent(t, dbURL, uid, attempt, n, "usage", `{"kind":"usage","usage":`+usage+`}`)
}

func insertEvent(t *testing.T, dbURL, uid, attempt string, n int, kind, body string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO run_events (task_uid, event_id, kind, attempt, body, bytes)
		VALUES ($1, $2, $3, $4, $5::json, length($5::text))`, uid, uid+":"+strconv.Itoa(n), kind, attempt, body)
}

func TestTaskUsageAggregatesEachAttempt(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertStream(t, dbURL, "aa", 101, 1, "a1", "a2")
	insertStream(t, dbURL, "bb", 101, 2, "b1")
	insertStream(t, dbURL, "cc", 101, 3)
	insertStream(t, dbURL, "dd", 102, 4)
	// a1: two running totals (the last counts), message-scope usage and
	// another kind ignored.
	insertUsage(t, dbURL, "aa", "a1", 1, `{"scope":"session","inputTokens":1,"costUSD":"0.1"}`)
	insertUsage(t, dbURL, "aa", "a1", 2, `{"scope":"message","inputTokens":99}`)
	insertEvent(t, dbURL, "aa", "a1", 3, "message", `{"kind":"message","usage":{"scope":"session"}}`)
	insertUsage(t, dbURL, "aa", "a1", 4, `{"scope":"session","inputTokens":3,"costUSD":"0.4182"}`)
	// b1: steps summed; a malformed cost and counter are left out.
	insertUsage(t, dbURL, "bb", "b1", 1, `{"scope":"step","inputTokens":3120,"outputTokens":214,`+
		`"cacheReadTokens":10240,"cacheWriteTokens":2048,"reasoningTokens":1,"costUSD":"0.0215"}`)
	insertUsage(t, dbURL, "bb", "b1", 2, `{"scope":"step","inputTokens":410,"outputTokens":19,`+
		`"cacheReadTokens":13312,"costUSD":"0.0094"}`)
	insertUsage(t, dbURL, "bb", "b1", 3, `{"scope":"step","inputTokens":-5,"outputTokens":1.5,"costUSD":"1e3"}`)
	// An event of another task's stream is not read.
	insertUsage(t, dbURL, "dd", "d1", 1, `{"scope":"session","costUSD":"9"}`)

	got, err := web.TaskUsage(ctx, 101, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 || len(got.Streams) != 3 || got.Streams[0].TaskUID != "aa" ||
		!reflect.DeepEqual(streamSummary(got.Streams)[0], `aa:run-aa::a1={"id":"a1"}:a2={"id":"a2"}`) {
		t.Fatalf("TaskUsage streams = %q, total %d", streamSummary(got.Streams), got.Total)
	}
	want := []store.AttemptUsage{
		{TaskUID: "aa", Attempt: "a1", Session: json.RawMessage(`{"scope":"session","inputTokens":3,"costUSD":"0.4182"}`)},
		{TaskUID: "bb", Attempt: "b1", Steps: 3, StepsPriced: 2, StepCost: "0.0309",
			StepTokens: store.UsageTokens{Input: 3530, Output: 233, CacheRead: 23552, CacheWrite: 2048, Reasoning: 1}},
	}
	if !reflect.DeepEqual(got.Usage, want) {
		t.Fatalf("TaskUsage usage = %+v, want %+v", got.Usage, want)
	}
}

func TestTaskUsageAttemptWithSessionAndSteps(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertStream(t, dbURL, "aa", 101, 1)
	insertUsage(t, dbURL, "aa", "a1", 1, `{"scope":"step","outputTokens":4}`)
	insertUsage(t, dbURL, "aa", "a1", 2, `{"scope":"session","outputTokens":5}`)
	got, err := web.TaskUsage(ctx, 101, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.AttemptUsage{{TaskUID: "aa", Attempt: "a1", Session: json.RawMessage(`{"scope":"session","outputTokens":5}`),
		Steps: 1, StepTokens: store.UsageTokens{Output: 4}}}
	if !reflect.DeepEqual(got.Usage, want) {
		t.Fatalf("TaskUsage usage = %+v, want %+v", got.Usage, want)
	}
}

func TestTaskUsageReadsOnlyTheLimitMostRecentStreams(t *testing.T) {
	_, web, dbURL := webStore(t)
	insertStream(t, dbURL, "aa", 101, 1)
	insertStream(t, dbURL, "bb", 101, 2)
	insertUsage(t, dbURL, "aa", "a1", 1, `{"scope":"session","costUSD":"1"}`)
	insertUsage(t, dbURL, "bb", "b1", 1, `{"scope":"session","costUSD":"2"}`)
	got, err := web.TaskUsage(ctx, 101, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || len(got.Streams) != 1 || got.Streams[0].TaskUID != "bb" ||
		len(got.Usage) != 1 || got.Usage[0].TaskUID != "bb" {
		t.Fatalf("TaskUsage limit 1 = %+v", got)
	}
	none, err := web.TaskUsage(ctx, 103, 10)
	if err != nil || none.Total != 0 || len(none.Streams) != 0 || len(none.Usage) != 0 {
		t.Fatalf("TaskUsage of a task without streams = %+v, %v", none, err)
	}
}
