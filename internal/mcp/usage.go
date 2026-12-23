package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/sperano/gordon/internal/pageview"
	"github.com/sperano/gordon/internal/runcost"
	"github.com/sperano/gordon/internal/store"
)

// ToolUsageReport aggregates how Gordon was used over a window.
const ToolUsageReport = "usage_report"

// usage_report's window bounds, in days, and the cap on its entry
// groups (a group lands in the agent's context).
const (
	UsageDefaultDays = 30
	UsageMaxDays     = 365
	UsageMaxEntries  = 300
	// usageMaxProjectBytes bounds the project filter.
	usageMaxProjectBytes = 64
)

// day is a usage window's unit.
const day = 24 * time.Hour

// usageRounding rounds the report's minutes and hours to a tenth.
const usageRounding = 10

// UsageReader reads the usage report (store.Store).
type UsageReader interface {
	UsageReport(ctx context.Context, w store.UsageWindow) (store.UsageReport, error)
}

// usageNote says what usage_report covers and what it does not.
const usageNote = "Counts, durations and costs only: no title, description or comment. tasks: the tasks created in the " +
	"window, by status now (deleted included). entries: the transcript entries recorded in the window by kind " +
	"and detail (owner_message and command: what the owner sent, by command; agent_reply ask: ask answers; " +
	"notice: Gordon's notices by kind; review_verdict: verdicts; pr_event, run_event, step), the largest counts " +
	"first. runs: the runs that ended in the window by variant and outcome, durations from their start event, " +
	"and their cost as the task cost page reads it (the runners' own figures, in USD as decimal strings): the " +
	"total and the median over the runs with a cost (priced_runs), and the token counters summed; cost_status " +
	"is complete, partial (some run reported no cost, a lower bound) or unknown (no cost and no cost_usd: " +
	"not zero; no tokens when no run reported usage). Runs whose streams are past the run event retention " +
	"have no usage. merges: the tasks whose first pull request merged in the window, with the medians per " +
	"task of the time from creation to merge, runs started, review verdicts and owner messages until then, " +
	"and of the cost of its runs that ended until then (over priced_tasks). statuses: per " +
	"status, the periods in it that ended in the window (the task left it) with their median and p90 minutes, " +
	"and the open tasks in it now (done and wont_do left out) with their median age in minutes at until; " +
	"status history is recorded only since it was added (December 2026), so a period that began before has " +
	"no duration or age and only counts. page_views: the web app's page " +
	"views by route pattern (no task id or project name) over the window's UTC days, today's so far " +
	"included, the most viewed first, then every page not viewed at 0; on no project, so empty with project. " +
	"Not covered: clicks or time spent on a page."

// UsageReport is usage_report's answer.
type UsageReport struct {
	Since            time.Time       `json:"since"`
	Until            time.Time       `json:"until"`
	Project          string          `json:"project,omitempty"`
	Tasks            []UsageTasks    `json:"tasks"`
	Entries          []UsageEntries  `json:"entries"`
	EntriesTruncated bool            `json:"entries_truncated,omitempty"`
	Runs             []UsageRuns     `json:"runs"`
	Merges           []UsageMerges   `json:"merges"`
	Statuses         []UsageStatuses `json:"statuses"`
	PageViews        []UsagePages    `json:"page_views"`
	Note             string          `json:"note"`
}

// UsageTasks counts the tasks of a project, mode and status.
type UsageTasks struct {
	Project string `json:"project"`
	Mode    string `json:"mode"`
	Status  string `json:"status"`
	Count   int    `json:"count"`
}

// UsageEntries counts the transcript entries of a project, kind and
// detail.
type UsageEntries struct {
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail,omitempty"`
	Count   int    `json:"count"`
}

// UsageRuns counts the ended runs of a project, variant and outcome;
// the durations are absent when no run of them has a start event.
type UsageRuns struct {
	Project       string   `json:"project"`
	Variant       string   `json:"variant"`
	Outcome       string   `json:"outcome"`
	Count         int      `json:"count"`
	MedianMinutes *float64 `json:"median_minutes,omitempty"`
	P90Minutes    *float64 `json:"p90_minutes,omitempty"`
	UsageRunCost
}

// UsageRunCost is what a group of runs cost: the status of the total
// (runcost's complete, partial or unknown), the total and the median of
// the runs with a cost (decimal USD strings, absent when unknown), how
// many runs have one, and the token counters summed (absent when no run
// reported usage).
type UsageRunCost struct {
	CostStatus    string              `json:"cost_status"`
	CostUSD       *string             `json:"cost_usd,omitempty"`
	MedianCostUSD *string             `json:"median_cost_usd,omitempty"`
	PricedRuns    int                 `json:"priced_runs"`
	Tokens        *UsageTokenCounters `json:"tokens,omitempty"`
}

// UsageTokenCounters are summed token counters, as the runners report
// them (never added across counters).
type UsageTokenCounters struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
	Reasoning  int64 `json:"reasoning"`
}

// UsageMerges is a project's merged tasks and what each took, as medians.
type UsageMerges struct {
	Project             string  `json:"project"`
	Merged              int     `json:"merged"`
	MedianHoursToMerge  float64 `json:"median_hours_to_merge"`
	MedianRuns          float64 `json:"median_runs"`
	MedianReviews       float64 `json:"median_review_verdicts"`
	MedianOwnerMessages float64 `json:"median_owner_messages"`
	WithBlocking        int     `json:"with_blocking_verdict"`
	// The median of the merged tasks' costs (of their runs that ended
	// until the merge), over the tasks with a cost, and its status, as
	// UsageRunCost's.
	CostStatus    string  `json:"cost_status"`
	MedianCostUSD *string `json:"median_cost_usd,omitempty"`
	PricedTasks   int     `json:"priced_tasks"`
}

// UsageStatuses is a project's time in a status: the periods that
// ended in the window and the tasks in it now; a duration or age is
// absent when no period of them has a recorded start.
type UsageStatuses struct {
	Project          string   `json:"project"`
	Status           string   `json:"status"`
	Ended            int      `json:"ended"`
	MedianMinutes    *float64 `json:"median_minutes,omitempty"`
	P90Minutes       *float64 `json:"p90_minutes,omitempty"`
	Current          int      `json:"current"`
	MedianAgeMinutes *float64 `json:"median_age_minutes,omitempty"`
}

// UsagePages counts the views of one of the web app's pages.
type UsagePages struct {
	Route string `json:"route"`
	Views int    `json:"views"`
}

// usageTool is usage_report's tools/list entry: no task.
var usageTool = tool{Name: ToolUsageReport, Title: "Usage report",
	Description: fmt.Sprintf("How the owner used Gordon over the last days (default %d, at most %d), in one "+
		"project or all: tasks created by mode and status, transcript entries by kind and detail (commands, "+
		"asks, notices, review verdicts, pull request and run events), runs by variant and outcome with their "+
		"durations, cost and tokens, per project what a merged task took (time, runs, review verdicts, "+
		"owner messages, cost), the time tasks spend in each status (ended periods and the tasks in it now), "+
		"and the web app's page views by route (every project only). "+
		"Read it to answer what could be improved in Gordon or in how it is used; note says what it covers.",
		UsageDefaultDays, UsageMaxDays),
	InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"days": map[string]any{"type": "integer", "minimum": 1, "maximum": UsageMaxDays,
			"description": "How many days back from now; omitted takes the default."},
		"project": map[string]any{"type": "string", "maxLength": usageMaxProjectBytes,
			"description": "One project's name; omitted: every project."},
	}},
	Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}}

type usageArgs struct {
	Days    *int   `json:"days"`
	Project string `json:"project"`
}

func (s *Server) usageReport(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
	var a usageArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	days := UsageDefaultDays
	if a.Days != nil {
		if *a.Days < 1 || *a.Days > UsageMaxDays {
			return nil, invalid("days must be from 1 to %d", UsageMaxDays)
		}
		days = *a.Days
	}
	if len(a.Project) > usageMaxProjectBytes {
		return nil, invalid("project must be at most %d bytes", usageMaxProjectBytes)
	}
	if s.reads.Usage == nil {
		return nil, fail(ResultUnavailable, "usage report unavailable here")
	}
	until := s.now().UTC()
	w := store.UsageWindow{Since: until.Add(-time.Duration(days) * day), Until: until, Project: a.Project,
		MaxEntryRows: UsageMaxEntries}
	r, err := s.reads.Usage.UsageReport(ctx, w)
	if err != nil {
		return nil, s.unavailable("usage report", err)
	}
	return structured(usageAnswer(w, r)), nil
}

// usageAnswer is the store's report of w as usage_report answers it.
func usageAnswer(w store.UsageWindow, r store.UsageReport) UsageReport {
	out := UsageReport{Since: w.Since, Until: w.Until, Project: w.Project, EntriesTruncated: r.EntriesTruncated,
		Tasks: make([]UsageTasks, len(r.Tasks)), Entries: make([]UsageEntries, len(r.Entries)),
		Runs: make([]UsageRuns, len(r.Runs)), Merges: make([]UsageMerges, len(r.Merges)),
		Statuses: make([]UsageStatuses, len(r.Statuses)), PageViews: usagePages(w, r.PageViews), Note: usageNote}
	for i, c := range r.Tasks {
		out.Tasks[i] = UsageTasks(c)
	}
	for i, c := range r.Entries {
		out.Entries[i] = UsageEntries(c)
	}
	runs, merges := usageCosts(r.Costs)
	for i, c := range r.Runs {
		out.Runs[i] = UsageRuns{Project: c.Project, Variant: c.Variant, Outcome: c.Outcome, Count: c.Count,
			MedianMinutes: minutes(c.MedianSeconds), P90Minutes: minutes(c.P90Seconds),
			UsageRunCost: runCost(runcost.Summarize(runs[runGroup{c.Project, c.Variant, c.Outcome}]))}
	}
	for i, c := range r.Merges {
		cost := runcost.Summarize(merges[c.Project])
		out.Merges[i] = UsageMerges{Project: c.Project, Merged: c.Merged,
			MedianHoursToMerge: roundTenth(c.MedianSecondsToMerge / time.Hour.Seconds()), MedianRuns: c.MedianRuns,
			MedianReviews: c.MedianReviews, MedianOwnerMessages: c.MedianOwnerMessages, WithBlocking: c.WithBlocking,
			CostStatus: string(cost.Status), MedianCostUSD: usd(cost.MedianUSD), PricedTasks: cost.Priced}
	}
	for i, c := range r.Statuses {
		out.Statuses[i] = UsageStatuses{Project: c.Project, Status: c.Status, Ended: c.Ended,
			MedianMinutes: minutes(c.MedianSeconds), P90Minutes: minutes(c.P90Seconds), Current: c.Current,
			MedianAgeMinutes: minutes(c.MedianAgeSeconds)}
	}
	return out
}

// usagePages are the page views of w: the store's counts, then every
// page of pageview.Routes they lack at 0, so a page never opened is
// listed too; none for a window of one project (views are on none).
func usagePages(w store.UsageWindow, counts []store.UsagePageViewCount) []UsagePages {
	out := []UsagePages{}
	if w.Project != "" {
		return out
	}
	seen := make(map[string]bool, len(counts))
	for _, c := range counts {
		out = append(out, UsagePages(c))
		seen[c.Route] = true
	}
	for _, route := range pageview.Routes {
		if !seen[route] {
			out = append(out, UsagePages{Route: route})
		}
	}
	return out
}

// runGroup keys a runs group.
type runGroup struct{ project, variant, outcome string }

// usageCosts sums c's generations by runs group and its merged tasks by
// project, each generation or task one part.
func usageCosts(c store.UsageCosts) (map[runGroup][]runcost.Task, map[string][]runcost.Task) {
	x := runcost.NewIndex(c.Streams, c.Usage)
	runs := map[runGroup][]runcost.Task{}
	for _, g := range c.Generations {
		k := runGroup{g.Project, g.Variant, g.Outcome}
		runs[k] = append(runs[k], x.Sum(g.TaskUIDs))
	}
	merges := map[string][]runcost.Task{}
	for _, m := range c.Merged {
		merges[m.Project] = append(merges[m.Project], x.Sum(m.TaskUIDs))
	}
	return runs, merges
}

// runCost is s as a runs group answers it.
func runCost(s runcost.Summary) UsageRunCost {
	c := UsageRunCost{CostStatus: string(s.Status), CostUSD: usd(s.TotalUSD), MedianCostUSD: usd(s.MedianUSD),
		PricedRuns: s.Priced}
	if s.Tokens != nil {
		c.Tokens = &UsageTokenCounters{Input: s.Tokens.Input, Output: s.Tokens.Output,
			CacheRead: s.Tokens.CacheRead, CacheWrite: s.Tokens.CacheWrite, Reasoning: s.Tokens.Reasoning}
	}
	return c
}

// usd is a decimal cost, nil when unknown ("").
func usd(cost string) *string {
	if cost == "" {
		return nil
	}
	return &cost
}

// minutes is seconds in minutes, rounded to a tenth; nil stays nil.
func minutes(seconds *float64) *float64 {
	if seconds == nil {
		return nil
	}
	m := roundTenth(*seconds / time.Minute.Seconds())
	return &m
}

// roundTenth is v rounded to a tenth.
func roundTenth(v float64) float64 { return math.Round(v*usageRounding) / usageRounding }
