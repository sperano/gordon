// Package ghrate reads the GitHub App installation's API rate limits for
// the web header. Gordon's reads and writes and every agent's GH_TOKEN
// are installation tokens of the App, so they spend one budget per
// resource. The worker asks GET /rate_limit (which does not count against
// it) as the installation, on its interval, and stores the readings; the
// web mode reads them from the store, so it never holds a GitHub key.
package ghrate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/store"
)

// Resources are the budgets the header shows, in GitHub's names: the
// REST API's and the GraphQL API's.
var Resources = []string{"core", "graphql"}

// maxResponseBytes caps a /rate_limit answer (a few KiB).
const maxResponseBytes = 1 << 20

// Tokens mints the installation's tokens (githubapp.App).
type Tokens interface {
	Token(ctx context.Context, repo string, perms map[string]string) (string, error)
}

// Recorder stores the readings (store.Store).
type Recorder interface {
	RecordGitHubRateLimits(ctx context.Context, limits []store.GitHubRateLimit) error
}

// Poller reads the installation's rate limits and records them.
type Poller struct {
	App Tokens
	// BaseURL is the API base (https://api.github.com).
	BaseURL string
	HTTP    *http.Client
	Store   Recorder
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

// rateLimit is GitHub's /rate_limit answer, the resources' part.
type rateLimit struct {
	Resources map[string]struct {
		Limit     *int  `json:"limit"`
		Remaining *int  `json:"remaining"`
		Used      *int  `json:"used"`
		Reset     int64 `json:"reset"`
	} `json:"resources"`
}

// read asks GitHub for the installation's limits, with a token minted
// for no one repository with metadata: read only.
func (p *Poller) read(ctx context.Context) ([]store.GitHubRateLimit, error) {
	tok, err := p.App.Token(ctx, "", githubapp.Metadata)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+"/rate_limit", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github rate limit: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("github rate limit: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github rate limit: HTTP %d", resp.StatusCode)
	}
	return p.parse(data)
}

// parse is the Resources' readings of a /rate_limit answer; one that
// lacks a resource or a count is refused whole.
func (p *Poller) parse(data []byte) ([]store.GitHubRateLimit, error) {
	var out rateLimit
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("github rate limit: %w", err)
	}
	now := p.now()
	limits := make([]store.GitHubRateLimit, 0, len(Resources))
	for _, name := range Resources {
		r, ok := out.Resources[name]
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
