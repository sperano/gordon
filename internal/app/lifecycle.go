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
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/tasksync"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// vikunjaKinds are the action kinds the Vikunja writer performs.
var vikunjaKinds = []action.Kind{action.React, action.AddLabel, action.RemoveLabel, action.MoveBucket,
	action.MarkDone, action.PostNotice, action.Assign, action.AssignIfUnassigned, action.SyncLabel, action.Notify,
	action.CreatePushTask, action.CreateMajorTask, action.SetRelation, action.ProjectStatus, action.CreateSubtask,
	action.CreateTask, action.SetAgent, action.MoveTask}

// agentUsers are the routing configuration's agent variants, sorted.
func agentUsers(cfg config.Worker) []string {
	out := make([]string, 0, len(cfg.Routing.Variants))
	for v := range cfg.Routing.Variants {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// lifecycleExecutors registers the run cancellation, the retraction of
// queued messages and the review supersede (with Kelos), and under each kind the Vikunja writer (with a
// write token) and the GitHub writer (with the App) perform, routed by
// the target's provider: a provider without its writer defers the
// action, which stays queued.
func lifecycleExecutors(out map[action.Kind]worker.Executor, cfg config.Worker, s *store.Store, k *kelos.Client,
	app *githubapp.App, autoAssignUsers map[int64]int64, prs lifecycle.PullRequests) {
	if k != nil {
		out[action.CancelRun] = &submit.Canceller{Store: s, Kelos: k}
		out[action.RetractRun] = &submit.Retractor{Store: s, Kelos: k}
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
	vex := vikunjaExecutor(cfg, s, k, autoAssignUsers, prs)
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
	prs lifecycle.PullRequests) *lifecycle.Executor {
	l := cfg.Lifecycle
	if l.WriteTokenFile == "" {
		return nil
	}
	ex := &lifecycle.Executor{
		W:      &lifecycle.Writer{BaseURL: cfg.VikunjaURL, TokenFile: l.WriteTokenFile, HTTP: &http.Client{Timeout: cfg.UpstreamTimeout}},
		Policy: cfg.Routing.Policy, Agents: agentUsers(cfg), AutoAssignUsers: autoAssignUsers,
		Runs: s, Lock: s, Notices: s, Thread: thread{transcript.Thread{Store: s, Service: cfg.Routing.Policy.VikunjaServiceUser}, s},
		Sends: s, Tasks: s, Namespace: route.KelosNamespace,
		MaxRestarts: cfg.Restart.Max, Ntfy: ntfy(cfg),
		Links: links(cfg, s), VerboseStart: cfg.Lifecycle.VerboseStart,
		PushTasks: cfg.Routing.PushTasks, PushRows: s, Starts: s, Branches: s, TaskAgents: s, TaskMoves: s,
		Proposals: s, Uploads: s, Gordon: s, Projects: projectRefs(cfg.Routing),
		MajorTasks: cfg.Routing.MajorTasks, PRs: prs, MajorRows: s, ParallelProjects: cfg.Routing.ParallelProjects(),
	}
	if k != nil {
		ex.Messages, ex.Limits = taskMessages(k), taskLimits(k)
	}
	return ex
}

// projectRefs are the configured projects' names, Vikunja ids and
// auto-assign agents.
func projectRefs(c profile.Config) []lifecycle.ProjectRef {
	out := make([]lifecycle.ProjectRef, len(c.Projects))
	for i, p := range c.Projects {
		out[i] = lifecycle.ProjectRef{Name: p.Name, VikunjaID: p.VikunjaID, AutoAssignVariant: p.AutoAssignVariant}
	}
	return out
}

// thread is the lifecycle's task thread: its messages read through the
// transcript, its entries written to the store.
type thread struct {
	transcript.Thread
	*store.Store
}

// links make the notices' links to the task's page in the web app.
func links(cfg config.Worker, tasks lifecycle.TaskIDs) lifecycle.Links {
	return lifecycle.Links{Web: cfg.Lifecycle.WebURL, Tasks: tasks}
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

// endedHooks are the observer's hooks told once a finished run is
// recorded: the ended review run's check, which only reads and counts.
func endedHooks(cfg config.Worker, checks submit.CheckReader, m *metrics.Metrics,
	log *slog.Logger) []submit.FinishHook {
	return []submit.FinishHook{&submit.ReviewChecks{GitHub: checks, Projects: cfg.Routing.Projects, Metrics: m,
		Log: log.With("pass", "review-check")}}
}

// taskSyncer is the task sync, nil when its interval is off.
func taskSyncer(cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) *tasksync.Syncer {
	if cfg.Lifecycle.TaskSyncInterval <= 0 {
		return nil
	}
	ts := &tasksync.Syncer{Vikunja: vikunja, Store: s, Config: cfg.Routing, Metrics: m,
		Log: log.With("pass", "task-sync")}
	if cfg.Kelos != nil {
		ts.Choices = tasksync.Choices{Cores: cfg.Kelos.Dispatch.CoreLabels, Memory: cfg.Kelos.Dispatch.MemoryLabels}
	}
	return ts
}

// startTaskSync runs the task sync in g, on its interval, when it is on.
func startTaskSync(g *group, cfg config.Worker, s *store.Store, vikunja upstream.Vikunja, m *metrics.Metrics,
	log *slog.Logger) {
	ts := taskSyncer(cfg, s, vikunja, m, log)
	if ts == nil {
		return
	}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.Lifecycle.TaskSyncInterval, func(ctx context.Context) { ts.Once(ctx) }) //nolint:errcheck // logged and counted
		return nil
	})
}
