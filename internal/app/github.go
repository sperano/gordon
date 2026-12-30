package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/ghlife"
	"github.com/sperano/gordon/internal/ghrate"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// githubKinds are the action kinds the GitHub writer performs.
var githubKinds = []action.Kind{action.React, action.AddLabel, action.RemoveLabel, action.ConvertDraft, action.MarkReady,
	action.SkippedChecks, action.ReviewCheck, action.PostNotice, action.MergePullRequest, action.MergeNow,
	action.ClosePullRequest,
	action.TrialMerge, action.UpdateBranch, action.SiblingResolve, action.SiblingReplay, action.SiblingDiscard}

// newGitHubApp loads the GitHub App the writes act as, nil without
// GORDON_GITHUB_APP_DIR: GitHub actions then stay queued (deferred).
func newGitHubApp(cfg config.Worker) (*githubapp.App, error) {
	if cfg.GitHub.AppDir == "" {
		return nil, nil
	}
	return githubapp.Load(cfg.GitHub.AppDir, cfg.GitHubAPIURL, &http.Client{Timeout: cfg.UpstreamTimeout})
}

// githubExecutor is the GitHub writer's executor, acting as the App; with
// Kelos, its failure notices quote the Task's status message and its
// gave-up notices name the limit.
func githubExecutor(cfg config.Worker, s *store.Store, k *kelos.Client, app *githubapp.App) *ghlife.Executor {
	ex := &ghlife.Executor{
		W:      &ghlife.Writer{App: app, BaseURL: cfg.GitHubAPIURL, HTTP: &http.Client{Timeout: cfg.UpstreamTimeout}},
		Policy: cfg.Routing.Policy, Runs: s, Lock: s, Notices: s, MaxRestarts: cfg.Restart.Max,
		Links: links(cfg, s), Namespace: route.KelosNamespace, Drafts: s, Projects: cfg.Routing.Projects,
		Siblings: s, Bounds: &ghlife.ConflictBounds{Store: s, MaxRuns: cfg.GitHub.ConflictMaxRuns,
			RateFloor: cfg.GitHub.ConflictRateFloor},
	}
	if s != nil {
		// A nil *Store in the interface would not read as no ledger.
		ex.Resolutions = s
	}
	if k != nil {
		ex.Messages, ex.Limits = taskMessages(k), taskLimits(k)
	}
	return ex
}

// githubReconciler is the GitHub reconciliation, nil when it is off.
func githubReconciler(cfg config.Worker, s *store.Store, github upstream.GitHub, m *metrics.Metrics,
	log *slog.Logger) *ghlife.Reconciler {
	g := cfg.GitHub
	if g.ReconcileInterval <= 0 {
		return nil
	}
	return &ghlife.Reconciler{GitHub: github, Inbox: s, Config: cfg.Routing, Lookback: g.Lookback, Grace: g.Grace,
		Metrics: m, Log: log.With("pass", "github-reconcile")}
}

// startGitHubReconcile runs the GitHub reconciliation in g, when it is on.
func startGitHubReconcile(g *group, cfg config.Worker, s *store.Store, github upstream.GitHub, m *metrics.Metrics,
	log *slog.Logger) {
	gr := githubReconciler(cfg, s, github, m, log)
	if gr == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.GitHub.ReconcileInterval, func(ctx context.Context) { gr.Once(ctx) }) //nolint:errcheck // logged and counted
		return nil
	})
}

// conflictReconciler is the conflict reconciliation, nil when it is off.
func conflictReconciler(cfg config.Worker, s *store.Store, github upstream.GitHub, m *metrics.Metrics,
	log *slog.Logger) *ghlife.ConflictReconciler {
	if cfg.GitHub.ConflictInterval <= 0 {
		return nil
	}
	return &ghlife.ConflictReconciler{GitHub: github, Store: s, Config: cfg.Routing,
		MaxRuns: cfg.GitHub.ConflictMaxRuns, RateFloor: cfg.GitHub.ConflictRateFloor, Serialize: s.WithConflictPass,
		Metrics: m, Log: log.With("pass", "conflict-reconcile")}
}

// startConflictReconcile runs the conflict reconciliation in g, when it is
// on, and has proc kick it on every push it decides.
func startConflictReconcile(g *group, cfg config.Worker, s *store.Store, github upstream.GitHub, m *metrics.Metrics,
	log *slog.Logger, proc *worker.Processor) {
	cr := conflictReconciler(cfg, s, github, m, log)
	if cr == nil {
		return
	}
	proc.Pushed = cr.Kick
	g.Go(func(ctx context.Context) error {
		cr.Run(ctx, cfg.GitHub.ConflictInterval)
		return nil
	})
}

// rateLimitPoller reads the App installation's rate limits into the
// store for the web header, nil when it is off or there is no App. It
// reads through github's client as the installation: GitHub's headers,
// the upstream limit and metrics.
func rateLimitPoller(cfg config.Worker, s *store.Store, app *githubapp.App, github upstream.GitHub,
	log *slog.Logger) *ghrate.Poller {
	if cfg.GitHub.RateLimitInterval <= 0 || app == nil {
		return nil
	}
	return &ghrate.Poller{GitHub: github.AsInstallation(app), Store: s, Log: log.With("pass", "github-rate-limit")}
}

// startRateLimits runs the rate limit reads in g, when they are on.
func startRateLimits(g *group, cfg config.Worker, s *store.Store, app *githubapp.App, github upstream.GitHub,
	log *slog.Logger) {
	p := rateLimitPoller(cfg, s, app, github, log)
	if p == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.GitHub.RateLimitInterval, func(ctx context.Context) { p.Once(ctx) }) //nolint:errcheck // logged
		return nil
	})
}

// wireResolutionKick has the GitHub writer of ex kick the conflict
// reconciliation when a speculative resolution falls back, through
// proc.Pushed (set by startConflictReconcile before the outbox starts;
// nil while the reconciliation is off, and the kick does nothing).
func wireResolutionKick(ex map[action.Kind]worker.Executor, proc *worker.Processor) {
	bp, ok := ex[action.SiblingReplay].(worker.ByProvider)
	if !ok {
		return
	}
	gex, ok := bp.Executors[upstream.ProviderGitHub].(*ghlife.Executor)
	if !ok {
		return
	}
	gex.Kick = func(repo, branch string) {
		if push := proc.Pushed; push != nil {
			push(repo, branch)
		}
	}
}
