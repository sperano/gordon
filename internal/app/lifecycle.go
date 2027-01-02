package app

import (
	"context"
	"fmt"
	"log/slog"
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
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// taskKinds are the action kinds the task lifecycle's writer performs,
// on the task provider's targets (task/<Gordon id>, task/project/<id>).
var taskKinds = []action.Kind{action.AddLabel, action.RemoveLabel, action.MarkDone, action.PostNotice,
	action.Assign, action.AssignIfUnassigned, action.SyncLabel, action.Notify, action.CreatePushTask,
	action.CreateMajorTask, action.SetRelation, action.CreateSubtask, action.CreateTask, action.SetAgent,
	action.MoveTask}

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
// queued messages, the review supersede and a restart's deletion of its
// failed Task (with Kelos), and under each
// kind the task lifecycle's writer and the GitHub writer (with the App)
// perform, routed by the target's provider: a provider without its writer
// defers the action, which stays queued.
func lifecycleExecutors(out map[action.Kind]worker.Executor, cfg config.Worker, s *store.Store, k *kelos.Client,
	app *githubapp.App, prs lifecycle.PullRequests) {
	if k != nil {
		out[action.CancelRun] = &submit.Canceller{Store: s, Kelos: k}
		out[action.RetractRun] = &submit.Retractor{Store: s, Kelos: k}
		out[action.SupersedeReviews] = &submit.Superseder{Store: s, Kelos: k}
		out[action.DeleteRunTask] = &submit.RunTaskDeleter{Kelos: k}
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
	tex := taskExecutor(cfg, s, k, prs)
	register(upstream.ProviderTask, tex, taskKinds)
	if app != nil {
		gex := githubExecutor(cfg, s, k, app)
		gex.Tasks = tex
		register(upstream.ProviderGitHub, gex, githubKinds)
	}
	for kind, byProvider := range providers {
		out[kind] = worker.ByProvider{Executors: byProvider, Delay: cfg.Backoff.Max}
	}
}

// taskExecutor is the task lifecycle's executor; prs reads the pull
// requests its major-upgrade tasks describe.
func taskExecutor(cfg config.Worker, s *store.Store, k *kelos.Client, prs lifecycle.PullRequests) *lifecycle.Executor {
	ex := &lifecycle.Executor{
		Policy: cfg.Routing.Policy, Agents: agentUsers(cfg),
		Runs: s, Lock: s, Thread: thread{transcript.Thread{Store: s, Service: cfg.Routing.Policy.ServiceUser}, s},
		Sends: s, Tasks: s, Namespace: route.KelosNamespace,
		MaxRestarts: cfg.Restart.Max, Ntfy: ntfy(cfg),
		Links: links(cfg, s), VerboseStart: cfg.Lifecycle.VerboseStart,
		PushTasks: cfg.Routing.PushTasks, PushRows: s, Starts: s, Branches: s, TaskAgents: s, TaskMoves: s,
		Proposals: s, Uploads: s, Gordon: s, Projects: projectRefs(cfg.Routing), Requests: s,
		MajorTasks: cfg.Routing.MajorTasks, PRs: prs, MajorRows: s,
	}
	if k != nil {
		ex.Messages, ex.Limits = taskMessages(k), taskLimits(k)
	}
	return ex
}

// projectRefs are the configured projects' names, ids and auto-assign
// agents.
func projectRefs(c profile.Config) []lifecycle.ProjectRef {
	out := make([]lifecycle.ProjectRef, len(c.Projects))
	for i, p := range c.Projects {
		out[i] = lifecycle.ProjectRef{Name: p.Name, ID: p.ID, AutoAssignVariant: p.AutoAssignVariant}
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
		&submit.StepLogs{Store: s, Projects: cfg.Routing.Projects,
			Steps: cfg.Routing.PostMergeSteps}, &submit.RunStatus{Store: s}, &submit.PlanRuns{Store: s}}
}

// endedHooks are the observer's hooks told once a finished run is
// recorded: the ended review run's check, which only reads and counts.
func endedHooks(cfg config.Worker, checks submit.CheckReader, m *metrics.Metrics,
	log *slog.Logger) []submit.FinishHook {
	return []submit.FinishHook{&submit.ReviewChecks{GitHub: checks, Projects: cfg.Routing.Projects, Metrics: m,
		Log: log.With("pass", "review-check")}}
}
