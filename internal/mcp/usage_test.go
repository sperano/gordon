package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/pageview"
	"github.com/sperano/gordon/internal/store"
)

// fakeUsage answers report (or err) and records the window it was asked.
type fakeUsage struct {
	report store.UsageReport
	err    error
	asked  []store.UsageWindow
}

func (f *fakeUsage) UsageReport(_ context.Context, w store.UsageWindow) (store.UsageReport, error) {
	f.asked = append(f.asked, w)
	return f.report, f.err
}

var usageNow = time.Date(2026, 12, 21, 18, 30, 0, 0, time.UTC)

// withUsage is f reading usage from u, its clock at usageNow (in
// another zone: the window is reported in UTC).
func withUsage(f *fixture, u *fakeUsage) *fixture {
	f.server.reads.Usage = u
	f.server.now = func() time.Time { return usageNow.In(time.FixedZone("PST", -8*60*60)) }
	return f
}

func ptr(v float64) *float64 { return &v }

// unviewed is the page_views items of every page of pageview.Routes but
// viewed, at 0 views, each after a comma.
func unviewed(viewed ...string) string {
	var b strings.Builder
	for _, route := range pageview.Routes {
		if !slices.Contains(viewed, route) {
			b.WriteString(`,{"route":"` + route + `","views":0}`)
		}
	}
	return b.String()
}

// TestUsageReportAnswersTheStoresReport: an ask's call without
// arguments reads the default window up to now, every project, at most
// UsageMaxEntries entry groups; seconds become minutes and hours rounded
// to a tenth, a run or status group without durations or age leaves
// them out, as a run group without any stream leaves out its cost and
// tokens (unknown), and the page views list every page never viewed at
// 0 after the store's.
func TestUsageReportAnswersTheStoresReport(t *testing.T) {
	fake := &fakeUsage{report: store.UsageReport{
		Tasks:            []store.UsageTaskCount{{Project: "gordon", Mode: "do", Status: "done", Count: 4}},
		Entries:          []store.UsageEntryCount{{Project: "gordon", Kind: "command", Detail: "start", Count: 9}},
		EntriesTruncated: true,
		Runs: []store.UsageRunCount{
			{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", Count: 3, MedianSeconds: ptr(754),
				P90Seconds: ptr(1806)},
			{Project: "gordon", Variant: "codex", Outcome: "failed", Count: 1},
		},
		Merges: []store.UsageMergeCount{{Project: "gordon", Merged: 2, MedianSecondsToMerge: 5400 + 170,
			MedianRuns: 1.5, MedianReviews: 2, MedianOwnerMessages: 0.5, WithBlocking: 1}},
		Statuses: []store.UsageStatusCount{
			{Project: "gordon", Status: "waiting_on_you", Ended: 3, MedianSeconds: ptr(3603), P90Seconds: ptr(86406),
				Current: 2, MedianAgeSeconds: ptr(129)},
			{Project: "puckdb", Status: "review", Ended: 1, Current: 1},
		},
		PageViews: []store.UsagePageViewCount{{Route: "/tasks/:id", Views: 7}, {Route: "/board", Views: 2}},
	}}
	f := withUsage(newAskFixture(t), fake)
	r := f.call(ToolUsageReport, `{}`)
	since := usageNow.Add(-UsageDefaultDays * day)
	want := `{"since":"` + since.Format(time.RFC3339) + `","until":"2026-12-21T18:30:00Z",` +
		`"tasks":[{"project":"gordon","mode":"do","status":"done","count":4}],` +
		`"entries":[{"project":"gordon","kind":"command","detail":"start","count":9}],"entries_truncated":true,` +
		`"runs":[{"project":"gordon","variant":"claude-opus","outcome":"succeeded","count":3,` +
		`"median_minutes":12.6,"p90_minutes":30.1,"cost_status":"unknown","priced_runs":0},` +
		`{"project":"gordon","variant":"codex","outcome":"failed","count":1,"cost_status":"unknown",` +
		`"priced_runs":0}],` +
		`"merges":[{"project":"gordon","merged":2,"median_hours_to_merge":1.5,"median_runs":1.5,` +
		`"median_review_verdicts":2,"median_owner_messages":0.5,"with_blocking_verdict":1,` +
		`"cost_status":"unknown","priced_tasks":0}],` +
		`"statuses":[{"project":"gordon","status":"waiting_on_you","ended":3,"median_minutes":60.1,` +
		`"p90_minutes":1440.1,"current":2,"median_age_minutes":2.2},` +
		`{"project":"puckdb","status":"review","ended":1,"current":1}],` +
		`"page_views":[{"route":"/tasks/:id","views":7},{"route":"/board","views":2}` + unviewed("/tasks/:id", "/board") +
		`],"note":` + marshal(usageNote) + `}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("usage_report = %s\nwant %s", r.StructuredContent, want)
	}
	wantWindow := []store.UsageWindow{{Since: since, Until: usageNow, MaxEntryRows: UsageMaxEntries}}
	if !reflect.DeepEqual(fake.asked, wantWindow) {
		t.Fatalf("asked %+v, want %+v", fake.asked, wantWindow)
	}
	if f.observed[0] != "usage_report/ok" {
		t.Fatalf("observed %v", f.observed)
	}
}

// TestUsageReportTakesDaysAndProject: days sets the window's start, its
// bounds 1 and 365 included, and project filters it and is echoed; an
// empty report of one project answers empty lists, page views included
// (they are on no project).
func TestUsageReportTakesDaysAndProject(t *testing.T) {
	fake := &fakeUsage{}
	f := withUsage(newAskFixture(t), fake)
	r := f.call(ToolUsageReport, `{"days":7,"project":"puckdb"}`)
	since := usageNow.Add(-7 * day)
	want := `{"since":"` + since.Format(time.RFC3339) + `","until":"2026-12-21T18:30:00Z","project":"puckdb",` +
		`"tasks":[],"entries":[],"runs":[],"merges":[],"statuses":[],"page_views":[],"note":` + marshal(usageNote) + `}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("usage_report = %s\nwant %s", r.StructuredContent, want)
	}
	for _, args := range []string{`{"days":1}`, `{"days":365}`} {
		if r := f.call(ToolUsageReport, args); r.IsError {
			t.Fatalf("%s: tool error %s", args, r.StructuredContent)
		}
	}
	wantWindow := []store.UsageWindow{
		{Since: since, Until: usageNow, Project: "puckdb", MaxEntryRows: UsageMaxEntries},
		{Since: usageNow.Add(-day), Until: usageNow, MaxEntryRows: UsageMaxEntries},
		{Since: usageNow.Add(-UsageMaxDays * day), Until: usageNow, MaxEntryRows: UsageMaxEntries},
	}
	if !reflect.DeepEqual(fake.asked, wantWindow) {
		t.Fatalf("asked %+v, want %+v", fake.asked, wantWindow)
	}
}

// TestUsageReportListsEveryPageWithoutViews: an empty report of every
// project lists each page at 0, so a page never opened shows.
func TestUsageReportListsEveryPageWithoutViews(t *testing.T) {
	f := withUsage(newAskFixture(t), &fakeUsage{})
	r := f.call(ToolUsageReport, `{"days":1}`)
	var got UsageReport
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.PageViews) != len(pageview.Routes) {
		t.Fatalf("page_views = %+v, want every route", got.PageViews)
	}
	for i, route := range pageview.Routes {
		if got.PageViews[i] != (UsagePages{Route: route}) {
			t.Fatalf("page_views[%d] = %+v, want %s at 0", i, got.PageViews[i], route)
		}
	}
}

// TestPageViewRetentionCoversTheLongestWindow: the longest window, in
// UTC days, never reads a day the retention pruned.
func TestPageViewRetentionCoversTheLongestWindow(t *testing.T) {
	if UsageMaxDays >= pageview.RetentionDays {
		t.Fatalf("UsageMaxDays %d reaches past pageview.RetentionDays %d", UsageMaxDays, pageview.RetentionDays)
	}
}

// TestUsageReportRefusesBadArguments: days out of range, a project too
// long and an unknown argument are refused before any read.
func TestUsageReportRefusesBadArguments(t *testing.T) {
	fake := &fakeUsage{}
	f := withUsage(newAskFixture(t), fake)
	for args, msg := range map[string]string{
		`{"days":0}`:   "days must be from 1 to 365",
		`{"days":366}`: "days must be from 1 to 365",
		`{"project":"` + strings.Repeat("p", usageMaxProjectBytes+1) + `"}`: "project must be at most 64 bytes",
		`{"since":"2026-01-01"}`: `invalid arguments: json: unknown field "since"`,
	} {
		a := f.rpc("tools/call", `{"name":"usage_report","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != msg {
			t.Errorf("%s: error %+v, want %q", args, a.Error, msg)
		}
	}
	if len(fake.asked) != 0 {
		t.Fatalf("read %+v", fake.asked)
	}
}

// TestUsageReportUnavailable: a failed read and a server without a
// usage reader answer a tool error, observed as unavailable.
func TestUsageReportUnavailable(t *testing.T) {
	f := withUsage(newAskFixture(t), &fakeUsage{err: errors.New("db down")})
	if got := f.callError(ToolUsageReport, `{}`); got != "usage report unavailable, retry later" {
		t.Fatalf("failed read: %q", got)
	}
	f.server.reads.Usage = nil
	if got := f.callError(ToolUsageReport, `{}`); got != "usage report unavailable here" {
		t.Fatalf("no reader: %q", got)
	}
	if want := []string{"usage_report/unavailable", "usage_report/unavailable"}; !reflect.DeepEqual(f.observed, want) {
		t.Fatalf("observed %v, want %v", f.observed, want)
	}
}

// TestUsageReportForTheGlobalChatOnly: the global chat calls it without
// a task, and a run's task token does not have it.
func TestUsageReportForTheGlobalChatOnly(t *testing.T) {
	fake := &fakeUsage{}
	g := withUsage(globalChatFixture(t), fake)
	if r := g.call(ToolUsageReport, `{"days":1}`); r.IsError {
		t.Fatalf("global chat: %+v", r)
	}
	if len(fake.asked) != 1 || !fake.asked[0].Since.Equal(usageNow.Add(-day)) {
		t.Fatalf("global chat asked %+v", fake.asked)
	}
	f := withUsage(newFixture(t), fake)
	a := f.rpc("tools/call", `{"name":"usage_report","arguments":{}}`)
	if a.Error == nil || a.Error.Message != "unknown tool: usage_report" {
		t.Fatalf("task token: %+v", a.Error)
	}
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	for _, tl := range list.Tools {
		if tl.Name == ToolUsageReport {
			t.Fatal("a task token lists usage_report")
		}
	}
}

// usageStream is an ended stream uid with attempt a1.
func usageStream(uid string) store.RunStreamView {
	return store.RunStreamView{TaskUID: uid, RunName: "run-" + uid, Ended: "run_finished",
		Attempts: []store.RunAttempt{{ID: "a1"}}}
}

// sessionUsage is a session-scope total of stream uid's attempt a1.
func sessionUsage(uid, usage string) store.AttemptUsage {
	return store.AttemptUsage{TaskUID: uid, Attempt: "a1", Session: json.RawMessage(usage)}
}

// TestUsageReportCostsRunsAndMerges: a runs group sums its generations'
// costs and token counters and takes their median, a session-scope
// runner by its last total and a step-scope one by its steps (neither
// counted twice); a group whose run reported no usage is unknown, with no
// tokens; a merged task's cost is its streams' sum, the project's
// median over its tasks.
func TestUsageReportCostsRunsAndMerges(t *testing.T) {
	fake := &fakeUsage{report: store.UsageReport{
		Runs: []store.UsageRunCount{
			{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", Count: 3},
			{Project: "gordon", Variant: "codex", Outcome: "failed", Count: 1},
			{Project: "gordon", Variant: "opencode", Outcome: "succeeded", Count: 1},
		},
		Merges: []store.UsageMergeCount{{Project: "gordon", Merged: 2}},
		Costs: store.UsageCosts{
			Generations: []store.UsageGeneration{
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"aa"}},
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"bb"}},
				{Project: "gordon", Variant: "claude-opus", Outcome: "succeeded", TaskUIDs: []string{"cc"}},
				{Project: "gordon", Variant: "codex", Outcome: "failed"},
				{Project: "gordon", Variant: "opencode", Outcome: "succeeded", TaskUIDs: []string{"dd"}},
			},
			Merged: []store.UsageMergedStreams{
				{Project: "gordon", TaskID: 1, TaskUIDs: []string{"aa", "dd"}},
				{Project: "gordon", TaskID: 2, TaskUIDs: []string{"bb"}},
			},
			Streams: []store.RunStreamView{usageStream("aa"), usageStream("bb"), usageStream("cc"),
				usageStream("dd")},
			Usage: []store.AttemptUsage{
				sessionUsage("aa", `{"inputTokens":10,"outputTokens":2,"costUSD":"0.4182"}`),
				sessionUsage("bb", `{"inputTokens":5,"cacheReadTokens":7,"costUSD":"0.1"}`),
				sessionUsage("cc", `{"outputTokens":1,"reasoningTokens":4,"costUSD":"1.25"}`),
				{TaskUID: "dd", Attempt: "a1", Steps: 2, StepsPriced: 2, StepCost: "0.0309",
					StepTokens: store.UsageTokens{Input: 3530, Output: 233, CacheWrite: 2048}},
			},
		},
	}}
	f := withUsage(newAskFixture(t), fake)
	r := f.call(ToolUsageReport, `{}`)
	var got struct {
		Runs   []json.RawMessage `json:"runs"`
		Merges []json.RawMessage `json:"merges"`
	}
	if r.IsError {
		t.Fatalf("usage_report: %s", r.StructuredContent)
	}
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"project":"gordon","variant":"claude-opus","outcome":"succeeded","count":3,"cost_status":"complete",` +
			`"cost_usd":"1.7682","median_cost_usd":"0.4182","priced_runs":3,` +
			`"tokens":{"input":15,"output":3,"cache_read":7,"cache_write":0,"reasoning":4}}`,
		`{"project":"gordon","variant":"codex","outcome":"failed","count":1,"cost_status":"unknown",` +
			`"priced_runs":0}`,
		`{"project":"gordon","variant":"opencode","outcome":"succeeded","count":1,"cost_status":"complete",` +
			`"cost_usd":"0.0309","median_cost_usd":"0.0309","priced_runs":1,` +
			`"tokens":{"input":3530,"output":233,"cache_read":0,"cache_write":2048,"reasoning":0}}`,
	}
	if len(got.Runs) != len(want) {
		t.Fatalf("runs = %s\nwant %v", got.Runs, want)
	}
	for i, w := range want {
		if string(got.Runs[i]) != w {
			t.Fatalf("runs = %s\nwant %v", got.Runs, want)
		}
	}
	// Task 1: 0.4182 + 0.0309; task 2: 0.1; their mean 0.27455.
	wantMerge := `{"project":"gordon","merged":2,"median_hours_to_merge":0,"median_runs":0,` +
		`"median_review_verdicts":0,"median_owner_messages":0,"with_blocking_verdict":0,` +
		`"cost_status":"complete","median_cost_usd":"0.27455","priced_tasks":2}`
	if len(got.Merges) != 1 || string(got.Merges[0]) != wantMerge {
		t.Fatalf("merges = %s\nwant %s", got.Merges, wantMerge)
	}
}
