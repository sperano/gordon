package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/tasksync"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// vikunjaKinds are the action kinds the Vikunja writer performs.
var vikunjaKinds = []action.Kind{action.React, action.AddLabel, action.RemoveLabel, action.MoveBucket,
	action.MarkDone, action.PostNotice, action.Assign, action.AssignIfUnassigned, action.SyncLabel, action.Notify,
	action.CreatePushTask, action.CreateMajorTask, action.SetRelation, action.ProjectStatus}

// agentUsers are the routing configuration's agent variants, sorted.
func agentUsers(cfg config.Worker) []string {
	out := make([]string, 0, len(cfg.Routing.Variants))
	for v := range cfg.Routing.Variants {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// lifecycleExecutors registers the run cancellation and the review
// supersede (with Kelos), and under each kind the Vikunja writer (with a
// write token) and the GitHub writer (with the App) perform, routed by
// the target's provider: a provider without its writer defers the
// action, which stays queued.
func lifecycleExecutors(out map[action.Kind]worker.Executor, cfg config.Worker, s *store.Store, k *kelos.Client,
	app *githubapp.App, autoAssignUsers map[int64]int64, missing lifecycle.LabelMissing, prs lifecycle.PullRequests) {
	if k != nil {
		out[action.CancelRun] = &submit.Canceller{Store: s, Kelos: k}
		out[action.SupersedeReviews] = &submit.Superseder{Store: s, Kelos: k}
	}
	providers := map[action.Kind]map[string]worker.Executor{}
	register := func(provider string, ex worker.Executor, kinds []action.Kind) {
		for _, kind := range kinds {
			if providers[kind] == nil {
				providers[kind] = map[string]worker.Executor{}
			}
			providers[kind][provider] = ex
		}
	}
	vex := vikunjaExecutor(cfg, s, k, autoAssignUsers, missing, prs)
	if vex != nil {
		register(upstream.ProviderVikunja, vex, vikunjaKinds)
	}
	if app != nil {
		gex := githubExecutor(cfg, s, k, app)
		if vex != nil {
			gex.Vikunja = vex
		}
		register(upstream.ProviderGitHub, gex, githubKinds)
	}
	for kind, byProvider := range providers {
		out[kind] = worker.ByProvider{Executors: byProvider, Delay: cfg.Backoff.Max}
	}
}

// vikunjaExecutor is the Vikunja writer's executor, nil without a write
// token; prs reads the pull requests its major-upgrade tasks describe.
func vikunjaExecutor(cfg config.Worker, s *store.Store, k *kelos.Client, autoAssignUsers map[int64]int64,
	missing lifecycle.LabelMissing, prs lifecycle.PullRequests) *lifecycle.Executor {
	l := cfg.Lifecycle
	if l.WriteTokenFile == "" {
		return nil
	}
	ex := &lifecycle.Executor{
		W:      &lifecycle.Writer{BaseURL: cfg.VikunjaURL, TokenFile: l.WriteTokenFile, HTTP: &http.Client{Timeout: cfg.UpstreamTimeout}},
		Policy: cfg.Routing.Policy, Agents: agentUsers(cfg), AutoAssignUsers: autoAssignUsers,
		Runs: s, Lock: s, Tasks: s, Namespace: route.KelosNamespace,
		MaxRestarts: cfg.Restart.Max, Ntfy: ntfy(cfg),
		Links: links(cfg), VerboseStart: cfg.Lifecycle.VerboseStart,
		PushTasks: cfg.Routing.PushTasks, LabelMissing: missing,
		MajorTasks: cfg.Routing.MajorTasks, PRs: prs,
	}
	if k != nil {
		ex.Messages, ex.Limits = taskMessages(k), taskLimits(k)
	}
	return ex
}

// links are the notices' Lucarne and Sillage links.
func links(cfg config.Worker) lifecycle.Links {
	l := cfg.Lifecycle
	return lifecycle.Links{Lucarne: l.LucarneURL, Cluster: l.LucarneCluster, Namespace: route.KelosNamespace,
		Sillage: l.SillageURL, VikunjaWeb: cfg.Routing.Policy.VikunjaWebURL}
}

func resolveAutoAssignUsers(ctx context.Context, cfg config.Worker) (map[int64]int64, error) {
	out := map[int64]int64{}
	if cfg.Lifecycle.WriteTokenFile == "" {
		return out, nil
	}
	w := &lifecycle.Writer{BaseURL: cfg.VikunjaURL, TokenFile: cfg.Lifecycle.WriteTokenFile,
		HTTP: &http.Client{Timeout: cfg.UpstreamTimeout}}
	for _, project := range cfg.Routing.Projects {
		if project.AutoAssignVariant == "" {
			continue
		}
		id, ok, err := w.ProjectUser(ctx, project.VikunjaID, project.AutoAssignVariant)
		if err != nil {
			return nil, fmt.Errorf("resolve auto-assign user for project %s: %w", project.Name, err)
		}
		if !ok {
			return nil, fmt.Errorf("auto-assign user %q has no access to project %s", project.AutoAssignVariant, project.Name)
		}
		out[project.VikunjaID] = id
	}
	return out, nil
}

// taskLimits reads the limit that stopped a Task for its restart notices:
// "" for a Task gone or without a status, the error of a failed read.
func taskLimits(k *kelos.Client) lifecycle.TaskLimits {
	return func(ctx context.Context, name string) (string, error) {
		t, _, err := k.Get(ctx, name)
		switch {
		case kelos.IsNotFound(err):
			return "", nil
		case err != nil:
			return "", fmt.Errorf("limit of Task %s: %w", name, err)
		}
		return t.LimitType(), nil
	}
}

// taskMessages reads a Task's status message for its failure notice: ""
// for a Task gone or without a status, the error of a failed read (the
// notice retries rather than lose the message).
func taskMessages(k *kelos.Client) lifecycle.TaskMessages {
	return func(ctx context.Context, name string) (string, error) {
		t, _, err := k.Get(ctx, name)
		switch {
		case kelos.IsNotFound(err):
			return "", nil
		case err != nil:
			return "", fmt.Errorf("status message of Task %s: %w", name, err)
		case t.Status == nil:
			return "", nil
		}
		return t.Status.Message, nil
	}
}

// finishHooks are the observer's hooks: the completion record, the
// lifecycle's failure notices, the post-merge step logs, the task's
// status.
func finishHooks(cfg config.Worker, s *store.Store) []submit.FinishHook {
	return []submit.FinishHook{&submit.Completions{Store: s},
		&lifecycle.Failures{Store: s, Policy: cfg.Routing.Policy, Projects: cfg.Routing.Projects},
		&submit.StepLogs{Store: s, Projects: cfg.Routing.Projects}, &submit.RunStatus{Store: s}}
}

// vikunjaReconciler is the Vikunja reconciliation, nil when it is off.
func vikunjaReconciler(cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) *lifecycle.Reconciler {
	l := cfg.Lifecycle
	if l.ReconcileInterval <= 0 {
		return nil
	}
	return &lifecycle.Reconciler{Tasks: vikunja, Inbox: s, Held: s, Config: cfg.Routing,
		Lookback: l.Lookback, After: l.RedispatchAfter, Metrics: m, Log: log.With("pass", "vikunja-reconcile")}
}

// startVikunjaReconcile runs the Vikunja reconciliation in g, when it is on.
func startVikunjaReconcile(g *group, cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) {
	vr := vikunjaReconciler(cfg, s, vikunja, m, log)
	if vr == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.Lifecycle.ReconcileInterval, func(ctx context.Context) { vr.Once(ctx) }) //nolint:errcheck // logged and counted
		return nil
	})
}

// taskSyncer is the task sync, nil when the Vikunja reconciliation that
// paces it is off.
func taskSyncer(cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) *tasksync.Syncer {
	if cfg.Lifecycle.ReconcileInterval <= 0 {
		return nil
	}
	return &tasksync.Syncer{Vikunja: vikunja, Store: s, Config: cfg.Routing, Metrics: m,
		Log: log.With("pass", "task-sync")}
}

// startTaskSync runs the task sync in g, on the Vikunja reconciliation's
// interval, when it is on.
func startTaskSync(g *group, cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) {
	ts := taskSyncer(cfg, s, vikunja, m, log)
	if ts == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.Lifecycle.ReconcileInterval, func(ctx context.Context) { ts.Once(ctx) }) //nolint:errcheck // logged and counted
		return nil
	})
}

// labelMissing logs at error and counts a push task held back by a label
// Gordon's Vikunja user cannot see; m nil only counts nothing.
func labelMissing(m *metrics.Metrics, log *slog.Logger) lifecycle.LabelMissing {
	return func(rule, label string) {
		log.Error("push task not created: label not visible to Gordon's Vikunja user", "rule", rule, "label", label)
		if m != nil {
			m.PushTaskLabelMissing.Inc()
		}
	}
}
