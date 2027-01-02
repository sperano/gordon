package config

import (
	"time"
)

// GitHub is the worker's GitHub lifecycle configuration (Gordon 08).
type GitHub struct {
	// AppDir holds the GitHub App's keys (appID, installationID,
	// privateKey); LoadWorker requires it.
	AppDir string
	// ReconcileInterval paces the GitHub reconciliation (0: off).
	ReconcileInterval time.Duration
	// Lookback and Grace bound what it recovers: younger than Lookback,
	// older than Grace (the webhook may still be on its way).
	Lookback, Grace time.Duration
	// ConflictInterval paces the conflict reconciliation (0: off).
	ConflictInterval time.Duration
	// ConflictMaxRuns bounds the conflict runs in flight (0: unbounded);
	// ConflictRateFloor holds them back while the stored core budget has
	// fewer requests left, until its reset (0: off).
	ConflictMaxRuns, ConflictRateFloor int
	// RateLimitInterval paces the reads of the App installation's rate
	// limits for the web header (internal/ghrate; 0: off).
	RateLimitInterval time.Duration
}

// GitHub reconciliation defaults: the window a pass looks back over, and
// the grace left for a webhook to arrive first.
const (
	DefaultGitHubLookback = 24 * time.Hour
	DefaultGitHubGrace    = 10 * time.Minute
)

// DefaultGitHubRateLimitInterval paces the rate limit reads (GET
// /rate_limit does not count against the limit); a failed read keeps the
// last reading, which can then be older than this.
const DefaultGitHubRateLimitInterval = 5 * time.Minute

// Conflict run bounds: a merge to a Workspace's ref puts every open
// agent PR based on it in conflict at once, and each run spends the App
// installation's budget that deploys share. Two at a time, and none
// while fewer than a thousand core requests are left before the reset.
const (
	DefaultConflictMaxRuns   = 2
	DefaultConflictRateFloor = 1000
)

func (r *reader) github() GitHub {
	g := GitHub{AppDir: r.str("GORDON_GITHUB_APP_DIR", ""),
		ReconcileInterval: r.offDuration("GORDON_GITHUB_RECONCILE_INTERVAL"),
		Lookback:          r.duration("GORDON_GITHUB_RECONCILE_LOOKBACK", DefaultGitHubLookback),
		Grace:             r.duration("GORDON_GITHUB_RECONCILE_GRACE", DefaultGitHubGrace),
		ConflictInterval:  r.offDuration("GORDON_CONFLICT_RECONCILE_INTERVAL"),
		ConflictMaxRuns:   r.integer("GORDON_CONFLICT_MAX_RUNS", DefaultConflictMaxRuns, 0),
		ConflictRateFloor: r.integer("GORDON_CONFLICT_RATE_FLOOR", DefaultConflictRateFloor, 0),
		RateLimitInterval: r.offDurationOr("GORDON_GITHUB_RATE_LIMIT_INTERVAL", DefaultGitHubRateLimitInterval)}
	if g.Grace >= g.Lookback {
		r.fail("GORDON_GITHUB_RECONCILE_GRACE %s must be below GORDON_GITHUB_RECONCILE_LOOKBACK %s", g.Grace, g.Lookback)
	}
	return g
}

// checkGitHubWriter refuses a worker without the App to write and read
// GitHub as: its GitHub writes would queue for ever and its reads would
// carry no credential.
func (r *reader) checkGitHubWriter(c Worker) {
	if c.GitHub.AppDir == "" {
		r.fail("GORDON_GITHUB_APP_DIR is required: Gordon's GitHub writes and reads need it")
	}
}
