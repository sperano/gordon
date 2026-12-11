package graph_test

import (
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

const rateLimitsQuery = `{ githubRateLimits { resource limit remaining used resetsAt readAt } }`

func TestGitHubRateLimitsAnswerTheStoredReadings(t *testing.T) {
	reset := time.Date(2026, 12, 8, 19, 0, 0, 0, time.UTC)
	s := &graphtest.Store{RateLimits: []store.GitHubRateLimit{
		{Resource: "core", Limit: 9300, Remaining: 0, Used: 9300, ResetsAt: reset, ReadAt: limitsNow},
		{Resource: "graphql", Limit: 5000, Remaining: 4990, Used: 10, ResetsAt: reset, ReadAt: limitsNow}}}
	a := runResolver(t, limitsResolver(s), rateLimitsQuery)
	wantData(t, a, `{"githubRateLimits":[
		{"resource":"core","limit":9300,"remaining":0,"used":9300,"resetsAt":"2026-12-08T19:00:00Z","readAt":"2026-12-08T18:00:00Z"},
		{"resource":"graphql","limit":5000,"remaining":4990,"used":10,"resetsAt":"2026-12-08T19:00:00Z","readAt":"2026-12-08T18:00:00Z"}]}`)
}

func TestGitHubRateLimitsEmptyBeforeAReading(t *testing.T) {
	a := runResolver(t, limitsResolver(&graphtest.Store{}), rateLimitsQuery)
	wantData(t, a, `{"githubRateLimits":[]}`)
}

func TestGitHubRateLimitsStoreFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"GitHubRateLimits": errors.New("db down")}}
	a := runResolver(t, limitsResolver(s), `{ githubRateLimits { resource } }`)
	wantError(t, a, "db down", "null")
}
