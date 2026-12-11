package config

import (
	"strings"
	"testing"
	"time"
)

func TestGitHubDefaults(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	g := c.GitHub
	if g.AppDir != "/var/run/github-app" || g.ReconcileInterval != 0 || g.Lookback != DefaultGitHubLookback ||
		g.Grace != DefaultGitHubGrace || g.ConflictInterval != 0 || g.RateLimitInterval != 5*time.Minute {
		t.Fatalf("github defaults %+v: the App, no reconciliation, a day's window, rate limits every 5m", g)
	}
	if g.ConflictMaxRuns != 2 || g.ConflictRateFloor != 1000 {
		t.Fatalf("conflict bounds %d/%d, want 2 runs and a floor of 1000", g.ConflictMaxRuns, g.ConflictRateFloor)
	}
	if p := c.Routing.Policy; p.MaxRoundsPerPR != 50 || p.SuggestionsMaxRounds != 4 {
		t.Fatalf("round caps %d/%d, want values-hollingsworth's 50/4", p.MaxRoundsPerPR, p.SuggestionsMaxRounds)
	}
}

func TestGitHubOverrides(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_GITHUB_APP_DIR"] = "/etc/gordon/github-app"
	env["GORDON_GITHUB_RECONCILE_INTERVAL"] = "5m"
	env["GORDON_GITHUB_RECONCILE_LOOKBACK"] = "6h"
	env["GORDON_GITHUB_RECONCILE_GRACE"] = "1m"
	env["GORDON_CONFLICT_RECONCILE_INTERVAL"] = "10m"
	env["GORDON_GITHUB_RATE_LIMIT_INTERVAL"] = "1m"
	env["GORDON_CONFLICT_MAX_RUNS"] = "4"
	env["GORDON_CONFLICT_RATE_FLOOR"] = "0"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	g := c.GitHub
	if g.ConflictMaxRuns != 4 || g.ConflictRateFloor != 0 {
		t.Fatalf("conflict bounds %d/%d, want 4 and 0 (off)", g.ConflictMaxRuns, g.ConflictRateFloor)
	}
	if g.AppDir != "/etc/gordon/github-app" || g.ReconcileInterval != 5*time.Minute || g.Lookback != 6*time.Hour || g.Grace != time.Minute ||
		g.ConflictInterval != 10*time.Minute || g.RateLimitInterval != time.Minute {
		t.Fatalf("github overrides %+v", g)
	}
	if !strings.Contains(c.String(), "github_writer=true github_reconcile=5m0s conflict_reconcile=10m0s conflict_max_runs=4 conflict_rate_floor=0 github_rate_limit=1m0s") {
		t.Fatalf("start log %q", c.String())
	}
}

// TestGitHubRateLimitOff: "0" turns the rate limit reads off.
func TestGitHubRateLimitOff(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_GITHUB_RATE_LIMIT_INTERVAL"] = "0"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.GitHub.RateLimitInterval != 0 {
		t.Fatalf("rate limit interval %s, want 0 (off)", c.GitHub.RateLimitInterval)
	}
}

func TestGitHubRefusals(t *testing.T) {
	cases := map[string]struct {
		set  map[string]string
		want string
	}{
		"window inverted": {map[string]string{"GORDON_GITHUB_RECONCILE_LOOKBACK": "1m", "GORDON_GITHUB_RECONCILE_GRACE": "1m"},
			"GORDON_GITHUB_RECONCILE_GRACE 1m0s must be below GORDON_GITHUB_RECONCILE_LOOKBACK 1m0s"},
		"negative reconcile interval": {map[string]string{"GORDON_GITHUB_RECONCILE_INTERVAL": "-1m"},
			`GORDON_GITHUB_RECONCILE_INTERVAL="-1m"`},
		"negative conflict interval": {map[string]string{"GORDON_CONFLICT_RECONCILE_INTERVAL": "-1m"},
			`GORDON_CONFLICT_RECONCILE_INTERVAL="-1m"`},
		"negative conflict cap": {map[string]string{"GORDON_CONFLICT_MAX_RUNS": "-1"},
			`GORDON_CONFLICT_MAX_RUNS="-1": want an integer >= 0`},
		"negative conflict floor": {map[string]string{"GORDON_CONFLICT_RATE_FLOOR": "-1"},
			`GORDON_CONFLICT_RATE_FLOOR="-1": want an integer >= 0`},
		"negative rate limit interval": {map[string]string{"GORDON_GITHUB_RATE_LIMIT_INTERVAL": "-1m"},
			`GORDON_GITHUB_RATE_LIMIT_INTERVAL="-1m"`},
		"negative round cap": {map[string]string{"GORDON_ROUTING_CONFIG_FILE": `ROUTING:{"policy":{"max_rounds_per_pr":-1}}`},
			"max_rounds_per_pr and suggestions_max_rounds must not be negative"},
		"negative suggestions cap": {map[string]string{"GORDON_ROUTING_CONFIG_FILE": `ROUTING:{"policy":{"suggestions_max_rounds":-1}}`},
			"max_rounds_per_pr and suggestions_max_rounds must not be negative"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			setFiles(t, env, tc.set)
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, tc.want)
			}
		})
	}
}
