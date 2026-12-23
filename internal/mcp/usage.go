package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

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
const usageNote = "Counts and durations only: no title, description or comment. tasks: the tasks created in the " +
	"window, by status now (deleted included). entries: the transcript entries recorded in the window by kind " +
	"and detail (owner_message and command: what the owner sent, by command; agent_reply ask: ask answers; " +
	"notice: Gordon's notices by kind; review_verdict: verdicts; pr_event, run_event, step), the largest counts " +
	"first. runs: the runs that ended in the window by variant and outcome, durations from their start event. " +
	"merges: the tasks whose first pull request merged in the window, with the medians per task of the time " +
	"from creation to merge, runs started, review verdicts and owner messages until then. statuses: per " +
	"status, the periods in it that ended in the window (the task left it) with their median and p90 minutes, " +
	"and the open tasks in it now (done and wont_do left out) with their median age in minutes at until; " +
	"status history is recorded only since it was added (December 2026), so a period that began before has " +
	"no duration or age and only counts. Not covered: run cost and tokens (per task in the web app), web app use."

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

// usageTool is usage_report's tools/list entry: no task.
var usageTool = tool{Name: ToolUsageReport, Title: "Usage report",
	Description: fmt.Sprintf("How the owner used Gordon over the last days (default %d, at most %d), in one "+
		"project or all: tasks created by mode and status, transcript entries by kind and detail (commands, "+
		"asks, notices, review verdicts, pull request and run events), runs by variant and outcome with their "+
		"durations, per project what a merged task took (time, runs, review verdicts, owner messages), and "+
		"the time tasks spend in each status (ended periods and the tasks in it now). "+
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
		Statuses: make([]UsageStatuses, len(r.Statuses)), Note: usageNote}
	for i, c := range r.Tasks {
		out.Tasks[i] = UsageTasks(c)
	}
	for i, c := range r.Entries {
		out.Entries[i] = UsageEntries(c)
	}
	for i, c := range r.Runs {
		out.Runs[i] = UsageRuns{Project: c.Project, Variant: c.Variant, Outcome: c.Outcome, Count: c.Count,
			MedianMinutes: minutes(c.MedianSeconds), P90Minutes: minutes(c.P90Seconds)}
	}
	for i, c := range r.Merges {
		out.Merges[i] = UsageMerges{Project: c.Project, Merged: c.Merged,
			MedianHoursToMerge: roundTenth(c.MedianSecondsToMerge / time.Hour.Seconds()), MedianRuns: c.MedianRuns,
			MedianReviews: c.MedianReviews, MedianOwnerMessages: c.MedianOwnerMessages, WithBlocking: c.WithBlocking}
	}
	for i, c := range r.Statuses {
		out.Statuses[i] = UsageStatuses{Project: c.Project, Status: c.Status, Ended: c.Ended,
			MedianMinutes: minutes(c.MedianSeconds), P90Minutes: minutes(c.P90Seconds), Current: c.Current,
			MedianAgeMinutes: minutes(c.MedianAgeSeconds)}
	}
	return out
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
