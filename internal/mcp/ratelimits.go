package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// ToolGitHubRateLimits reads the GitHub App installation's rate limits.
const ToolGitHubRateLimits = "github_rate_limits"

// RateLimitHistory is how many readings of each resource
// github_rate_limits answers: two hours at the worker's default interval
// of five minutes with one replica. Every worker replica records its own
// readings into the shared history, so with N replicas they span about
// two hours divided by N; the burn rate stays right, since each reading
// is the installation's total.
const RateLimitHistory = 24

// burnRateDecimals rounds used_per_minute to a tenth.
const burnRateDecimals = 10

// RateLimitReader reads the stored rate limit readings (store.Store).
type RateLimitReader interface {
	// GitHubRateLimitHistory are each resource's latest perResource
	// readings, by resource, oldest first.
	GitHubRateLimitHistory(ctx context.Context, perResource int) ([]store.GitHubRateLimit, error)
}

// rateLimitAttribution is what Gordon knows of who spends the budget.
const rateLimitAttribution = "Not attributed per caller: Gordon's own GitHub reads and writes and every agent's " +
	"GH_TOKEN are installation tokens of the same GitHub App, so they spend one budget per resource, and " +
	"GitHub's /rate_limit reports only its total. Gordon stores no per-caller count; the worker's metrics " +
	"(gordon_upstream_requests_total{provider=\"github\"} for its reads, gordon_action_attempts_total for its " +
	"writes) count its own calls, not the agents'."

// rateLimitsEmpty is the note of an answer without a reading.
const rateLimitsEmpty = "No reading stored yet: the worker reads the rate limits on its " +
	"GORDON_GITHUB_RATE_LIMIT_INTERVAL, and stores none while that is off or no GitHub App is configured. "

// RateLimits is github_rate_limits' answer.
type RateLimits struct {
	Resources []RateLimitResource `json:"resources"`
	// Note says what is known of who spends the budget.
	Note string `json:"note"`
}

// RateLimitResource is one resource's (core, graphql) latest reading,
// its burn rate and its recent readings.
type RateLimitResource struct {
	Resource string `json:"resource"`
	RateLimitReading
	// UsedPerMinute is the requests spent per minute between the oldest
	// and the latest reading of the current window (same resets_at);
	// absent with fewer than two such readings.
	UsedPerMinute *float64 `json:"used_per_minute,omitempty"`
	// History are the latest readings, oldest first, the latest included.
	History []RateLimitReading `json:"history"`
}

// RateLimitReading is one reading of a resource.
type RateLimitReading struct {
	Limit     int       `json:"limit"`
	Used      int       `json:"used"`
	Remaining int       `json:"remaining"`
	ResetsAt  time.Time `json:"resets_at"`
	ReadAt    time.Time `json:"read_at"`
}

// rateLimitsTool is github_rate_limits' tools/list entry: no task, no
// argument.
var rateLimitsTool = tool{Name: ToolGitHubRateLimits, Title: "GitHub rate limits",
	Description: fmt.Sprintf("The GitHub App installation's API rate limits that Gordon and every agent's "+
		"GH_TOKEN share, per resource (core, graphql): the latest reading (limit, used, remaining, resets_at, "+
		"read_at), used_per_minute over the current window and the last %d readings, oldest first. note says "+
		"what is known of who spends it.", RateLimitHistory),
	InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}}

func (s *Server) githubRateLimits(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
	if err := decodeArgs(raw, &struct{}{}); err != nil {
		return nil, err
	}
	if s.reads.RateLimits == nil {
		return nil, fail(ResultUnavailable, "rate limits unavailable here")
	}
	readings, err := s.reads.RateLimits.GitHubRateLimitHistory(ctx, RateLimitHistory)
	if err != nil {
		return nil, s.unavailable("rate limits", err)
	}
	out := RateLimits{Resources: rateLimitResources(readings), Note: rateLimitAttribution}
	if len(out.Resources) == 0 {
		out.Note = rateLimitsEmpty + rateLimitAttribution
	}
	return structured(out), nil
}

// rateLimitResources groups readings (by resource, oldest first) into
// their resources.
func rateLimitResources(readings []store.GitHubRateLimit) []RateLimitResource {
	out := []RateLimitResource{}
	for _, l := range readings {
		r := RateLimitReading{Limit: l.Limit, Used: l.Used, Remaining: l.Remaining, ResetsAt: l.ResetsAt, ReadAt: l.ReadAt}
		if n := len(out); n == 0 || out[n-1].Resource != l.Resource {
			out = append(out, RateLimitResource{Resource: l.Resource})
		}
		last := &out[len(out)-1]
		last.History = append(last.History, r)
		last.RateLimitReading = r
	}
	for i := range out {
		out[i].UsedPerMinute = usedPerMinute(out[i].History)
	}
	return out
}

// usedPerMinute is the burn rate between the oldest reading of the
// latest one's window and the latest; nil without two such readings.
func usedPerMinute(history []RateLimitReading) *float64 {
	latest := history[len(history)-1]
	first := latest
	for i := len(history) - 1; i >= 0 && history[i].ResetsAt.Equal(latest.ResetsAt); i-- {
		first = history[i]
	}
	minutes := latest.ReadAt.Sub(first.ReadAt).Minutes()
	if minutes <= 0 {
		return nil
	}
	rate := math.Round(float64(latest.Used-first.Used)/minutes*burnRateDecimals) / burnRateDecimals
	return &rate
}
