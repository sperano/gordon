package upstream

import (
	"context"

	"github.com/sperano/gordon/internal/githubapp"
)

// rateLimitPath is GitHub's rate limit read, which counts against no
// budget.
const rateLimitPath = "/rate_limit"

// RateLimit is one resource's budget in a /rate_limit answer; a count
// the answer lacks is nil.
type RateLimit struct {
	Limit     *int  `json:"limit"`
	Remaining *int  `json:"remaining"`
	Used      *int  `json:"used"`
	Reset     int64 `json:"reset"`
}

// RateLimits reads the budgets of the reader's credential, by GitHub's
// resource name (core, graphql, ...).
func (g GitHub) RateLimits(ctx context.Context) (map[string]RateLimit, error) {
	var out struct {
		Resources map[string]RateLimit `json:"resources"`
	}
	if err := g.Client.get(ctx, rateLimitPath, nil, &out, nil); err != nil {
		return nil, err
	}
	return out.Resources, nil
}

// AsInstallation is g reading as the App installation itself
// (GitHubInstallationAuth) rather than as a repository: the same
// provider, headers, limit and observer, so its reads count with g's.
func (g GitHub) AsInstallation(app AppTokens) GitHub {
	c := *g.Client
	c.Auth = GitHubInstallationAuth{App: app}
	return GitHub{Client: &c}
}

// GitHubInstallationAuth authorizes GitHub reads that name no repository
// (the installation's rate limits) with an installation token minted for
// no one repository with githubapp.Metadata: read only.
type GitHubInstallationAuth struct{ App AppTokens }

// Authorization mints (or reuses) the installation's metadata token,
// whatever the path; its failures are classed as GitHubAppAuth's.
func (a GitHubInstallationAuth) Authorization(ctx context.Context, _ string) (string, error) {
	return mintAuthorization(ctx, a.App, "", githubapp.Metadata)
}
