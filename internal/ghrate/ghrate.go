// Package ghrate reads the GitHub App installation's API rate limits for
// the web header. Gordon's reads and writes and every agent's GH_TOKEN
// are installation tokens of the App, so they spend one budget per
// resource. The worker asks GET /rate_limit (which does not count against
// it) as the installation, on its interval, and stores the readings; the
// web mode reads them from the store, so it never holds a GitHub key.
package ghrate

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// Resources are the budgets the header shows, in GitHub's names: the
// REST API's and the GraphQL API's.
var Resources = []string{"core", "graphql"}

// GitHub reads the installation's budgets (upstream.GitHub reading as the
// installation, AsInstallation).
type GitHub interface {
	RateLimits(ctx context.Context) (map[string]upstream.RateLimit, error)
}

// Recorder stores the readings (store.Store).
type Recorder interface {
	RecordGitHubRateLimits(ctx context.Context, limits []store.GitHubRateLimit) error
}

// Poller reads the installation's rate limits and records them.
type Poller struct {
	GitHub GitHub
	Store  Recorder
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// Once reads and records the Resources' limits; a failure is logged and
// returned, and the stored readings stay as they were.
func (p *Poller) Once(ctx context.Context) error {
	limits, err := p.read(ctx)
	if err == nil {
		err = p.Store.RecordGitHubRateLimits(ctx, limits)
	}
	if err != nil {
		p.Log.Warn("github rate limit not read", "err", err)
	}
	return err
}

// read asks GitHub for the installation's limits.
func (p *Poller) read(ctx context.Context) ([]store.GitHubRateLimit, error) {
	resources, err := p.GitHub.RateLimits(ctx)
	if err != nil {
		return nil, fmt.Errorf("github rate limit: %w", err)
	}
	return p.parse(resources)
}

// parse is the Resources' readings of a /rate_limit answer; one that
// lacks a resource or a count is refused whole.
func (p *Poller) parse(resources map[string]upstream.RateLimit) ([]store.GitHubRateLimit, error) {
	now := p.now()
	limits := make([]store.GitHubRateLimit, 0, len(Resources))
	for _, name := range Resources {
		r, ok := resources[name]
		if !ok || r.Limit == nil || r.Remaining == nil || r.Used == nil || r.Reset <= 0 ||
			*r.Limit < 0 || *r.Remaining < 0 || *r.Used < 0 {
			return nil, fmt.Errorf("github rate limit: no valid %s resource in the answer", name)
		}
		limits = append(limits, store.GitHubRateLimit{Resource: name, Limit: *r.Limit, Remaining: *r.Remaining,
			Used: *r.Used, ResetsAt: time.Unix(r.Reset, 0).UTC(), ReadAt: now})
	}
	return limits, nil
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}
