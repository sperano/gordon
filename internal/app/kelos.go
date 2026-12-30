package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/alerttriage"
	"github.com/sperano/gordon/internal/argocd"
	"github.com/sperano/gordon/internal/asklane"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/globalsession"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/sessionrestart"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/taskflag"
	"github.com/sperano/gordon/internal/worker"
)

// newKelos is the Kelos Task API client, nil without a dispatch
// configuration.
func newKelos(cfg config.Worker, m *metrics.Metrics) (*kelos.Client, error) {
	if cfg.Kelos == nil {
		return nil, nil
	}
	hc, err := kelos.NewHTTPClient(cfg.Kelos.CAFile, cfg.UpstreamTimeout)
	if err != nil {
		return nil, err
	}
	return &kelos.Client{BaseURL: cfg.Kelos.APIURL, Namespace: cfg.Kelos.Dispatch.Namespace,
		TokenFile: cfg.Kelos.TokenFile, HTTP: hc,
		Observe: func(op, result string, d time.Duration) {
			op = metrics.Bound(op, kelos.Ops)
			m.Kelos.WithLabelValues(op, metrics.Bound(result, kelos.Results)).Inc()
			m.KelosDuration.WithLabelValues(op).Observe(d.Seconds())
		}}, nil
}

// executors are the outbox executors of this release: the task flag
// and resources writes to the store, Kelos Task submission, run cancellation and review
// supersede, the asks, the chat Sessions' restarts and the global
// Session's replace when Kelos is configured, the web push of the owner's notifications, the image build Tasks' creation and
// deletion when they are on (buildTasksOn), the task lifecycle's writer and the
// GitHub writer with the App. A writer missing leaves its actions queued
// (deferred), never dropped. prs is the GitHub reader the lifecycle's
// writer reads pull requests through.
func executors(cfg config.Worker, s *store.Store, k *kelos.Client, app *githubapp.App, m *metrics.Metrics,
	log *slog.Logger, prs lifecycle.PullRequests, keys *mcp.Keyring) map[action.Kind]worker.Executor {
	out := map[action.Kind]worker.Executor{}
	if k != nil {
		submitter := &submit.Executor{Runs: s, Kelos: k, Limits: cfg.Kelos.Dispatch.Limits,
			BusyDelay: cfg.Kelos.BusyDelay, Secrets: k,
			Metrics: m, Log: log.With("executor", string(action.SubmitTask))}
		if keys != nil {
			// A nil *Keyring in the interface would mint with no key.
			submitter.MCPTokens = keys
		}
		if app != nil {
			// A nil *App in the interface would not be nil.
			submitter.Repositories = submit.AppRepositories{App: app}
			submitter.Projects, submitter.Notices = cfg.Routing.Projects, s
			submitter.Author = cfg.Routing.Policy.ServiceUser
		}
		out[action.SubmitTask] = submitter
		out[action.AskSession] = askExecutor(cfg, s, k, keys, log.With("executor", string(action.AskSession)))
		out[action.ChatSession] = askExecutor(cfg, s, k, keys, log.With("executor", string(action.ChatSession)))
		out[action.RestartSession] = &sessionrestart.Executor{Kelos: k, Store: s,
			Author: cfg.Routing.Policy.ServiceUser, Log: log.With("executor", string(action.RestartSession))}
		if g := cfg.Routing.GlobalSession; g != nil {
			out[action.ReplaceGlobalSession] = &globalsession.Executor{Kelos: k, Store: s, Global: *g,
				BusyDelay: cfg.Kelos.BusyDelay, Log: log.With("executor", string(action.ReplaceGlobalSession))}
		}
	}
	out[action.SetFixSuggestions] = taskflag.SuggestionsSetter{Store: s}
	out[action.SetResources] = taskflag.ResourcesSetter{Store: s}
	out[action.SetAccount] = taskflag.AccountSetter{Store: s}
	out[action.SetMode] = taskflag.ModeSetter{Store: s}
	out[action.EditTask] = taskflag.TaskEditor{Store: s}
	out[action.ApplyPlan] = taskflag.PlanApplier{Store: s, By: cfg.Routing.Policy.Owner}
	out[action.WebPush] = webPushExecutor(cfg, s)
	lifecycleExecutors(out, cfg, s, k, app, prs)
	buildExecutors(out, cfg, s, k)
	return out
}

// askExecutor posts ask-lane messages to the projects' warm Sessions
// through the Kelos API, in the Tasks' namespace; with keys, each carries
// its task's ask token, and an on-demand Session an ask finds missing is
// created from its template. A planning request of a project with a plan
// profile is handed to a plan run while its Session is busy. When Gordon owns the global Session (its
// templates), chats wait for its replace and run its template's refresh.
func askExecutor(cfg config.Worker, s *store.Store, k *kelos.Client, keys *mcp.Keyring,
	log *slog.Logger) *asklane.Executor {
	ex := &asklane.Executor{Kelos: k, Store: s, BusyDelay: cfg.Kelos.BusyDelay, Now: time.Now, Log: log,
		Author: cfg.Routing.Policy.ServiceUser, Owner: cfg.Routing.Policy.Owner,
		Dial: func(ctx context.Context, pod string) (asklane.Stream, error) {
			return k.Exec(ctx, pod, asklane.AgentContainer, asklane.RuntimeCommand)
		}}
	if keys != nil {
		// A nil *Keyring in the interface would mint with no key.
		ex.Tokens = keys
	}
	ex.PlanRuns = cfg.Routing.PlanRuns
	if sessions := cfg.Routing.OnDemandSessions(); sessions != nil {
		ex.OnDemand = &asklane.OnDemand{Sessions: sessions, Kelos: k}
	}
	if g := cfg.Routing.GlobalSession; g != nil && g.Managed() {
		ex.Global = &asklane.GlobalLifecycle{Config: *g, Store: s,
			Refresh: func(ctx context.Context, pod string, command []string) error {
				return k.Run(ctx, pod, asklane.AgentContainer, command)
			}}
	}
	return ex
}

// passes are the reconciler's Kelos passes: the run observer (which wakes
// the chains waiting for the slot a finished run frees), the limit
// restarts, the steps wait, the slot wake-ups' backstop, the subtask
// wakes' backstop, the complete parents' one-off sweep, the stale drafts' mark-ready, the stalled asks'
// notices, the global Session's (which creates or replaces it when
// Gordon owns it) and, with the routing file's alert_triage, the alert
// pass.
func passes(cfg config.Worker, s *store.Store, k *kelos.Client, syncs *argocd.Syncs, checks submit.CheckReader,
	m *metrics.Metrics, log *slog.Logger) []worker.Pass {
	if k == nil {
		return nil
	}
	slots := &worker.SlotWake{Store: s, Config: cfg.Routing, Interval: cfg.ReconcileInterval, Now: time.Now,
		Log: log.With("pass", "slot-wake")}
	out := []worker.Pass{&submit.Observer{Store: s, Kelos: k, Finished: finishHooks(cfg, s),
		Ended: endedHooks(cfg, checks, m, log), Freed: slots,
		Metrics: m, Log: log.With("pass", "observe")}, limitRestarts(cfg, s, k, m, log),
		stepsWait(cfg, s, syncs, log), slots, &worker.WakeBackstop{Store: s, Log: log.With("pass", "wake-backstop")},
		&worker.CompleteParentsSweep{Store: s, Config: cfg.Routing, Log: log.With("pass", "complete-parents")},
		&lifecycle.DraftSweep{Store: s, Projects: cfg.Routing.Projects, Log: log.With("pass", "draft-sweep")},
		&asklane.StallWatch{Store: s, Author: cfg.Routing.Policy.ServiceUser, Now: time.Now, Metrics: m,
			Log: log.With("pass", "ask-stall")},
		&globalsession.Pass{Store: s, Kelos: k, Global: cfg.Routing.GlobalSession, Namespace: route.KelosNamespace,
			Log: log.With("pass", "global-session")}}
	return append(out, alertPasses(cfg, s, m, log)...)
}

// alertPasses is the alert pass, when the routing file has an
// alert_triage.
func alertPasses(cfg config.Worker, s alerttriage.Store, m *metrics.Metrics, log *slog.Logger) []worker.Pass {
	a := cfg.Routing.AlertTriage
	if a == nil {
		return nil
	}
	settings := alerttriage.SettingsOf(*a)
	settings.Web, settings.NoAgentLabel = cfg.Lifecycle.WebURL, cfg.Routing.Policy.NoAgentLabel
	return []worker.Pass{&alerttriage.Pass{Store: s, Settings: settings,
		Author: cfg.Routing.Policy.ServiceUser, Now: time.Now, Metrics: m, Log: log.With("pass", "alerts")}}
}

// stepsWait is the steps wait pass; without an ArgoCD reader (syncs
// nil) it requeues nothing.
func stepsWait(cfg config.Worker, s *store.Store, syncs *argocd.Syncs, log *slog.Logger) *worker.StepsWait {
	w := &worker.StepsWait{Store: s, Config: cfg.Routing, Interval: cfg.ReconcileInterval, Now: time.Now,
		Log: log.With("pass", "steps-wait")}
	if syncs != nil {
		// A nil *Syncs in the interface would read with no client.
		w.Syncs = syncs
	}
	return w
}

// argoCDSyncs reads ArgoCD Applications through the Kelos API settings
// in the configured namespace; nil when none is configured.
func argoCDSyncs(cfg config.Worker, commits argocd.Commits) (*argocd.Syncs, error) {
	if cfg.Kelos == nil || cfg.Kelos.ArgoCDNamespace == "" {
		return nil, nil
	}
	hc, err := kelos.NewHTTPClient(cfg.Kelos.CAFile, cfg.UpstreamTimeout)
	if err != nil {
		return nil, err
	}
	return &argocd.Syncs{Apps: &argocd.Client{BaseURL: cfg.Kelos.APIURL, Namespace: cfg.Kelos.ArgoCDNamespace,
		TokenFile: cfg.Kelos.TokenFile, HTTP: hc}, Commits: commits}, nil
}

// limitRestarts is the limit restart pass.
func limitRestarts(cfg config.Worker, s *store.Store, k *kelos.Client, m *metrics.Metrics, log *slog.Logger) *restart.Reaper {
	return &restart.Reaper{Store: s, Kelos: k, Config: cfg.Routing, Accounts: s,
		MaxRestarts: cfg.Restart.Max, Grace: cfg.Restart.Grace, Fallback: cfg.Restart.Fallback,
		Metrics: m, Log: log.With("pass", "limit-restart")}
}
