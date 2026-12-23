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
// to a tenth, a run group without durations leaves them out, and the
// page views list every page never viewed at 0 after the store's.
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
		PageViews: []store.UsagePageViewCount{{Route: "/tasks/:id", Views: 7}, {Route: "/board", Views: 2}},
	}}
	f := withUsage(newAskFixture(t), fake)
	r := f.call(ToolUsageReport, `{}`)
	since := usageNow.Add(-UsageDefaultDays * day)
	want := `{"since":"` + since.Format(time.RFC3339) + `","until":"2026-12-21T18:30:00Z",` +
		`"tasks":[{"project":"gordon","mode":"do","status":"done","count":4}],` +
		`"entries":[{"project":"gordon","kind":"command","detail":"start","count":9}],"entries_truncated":true,` +
		`"runs":[{"project":"gordon","variant":"claude-opus","outcome":"succeeded","count":3,` +
		`"median_minutes":12.6,"p90_minutes":30.1},` +
		`{"project":"gordon","variant":"codex","outcome":"failed","count":1}],` +
		`"merges":[{"project":"gordon","merged":2,"median_hours_to_merge":1.5,"median_runs":1.5,` +
		`"median_review_verdicts":2,"median_owner_messages":0.5,"with_blocking_verdict":1}],` +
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
		`"tasks":[],"entries":[],"runs":[],"merges":[],"page_views":[],"note":` + marshal(usageNote) + `}`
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
