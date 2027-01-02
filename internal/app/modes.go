package app

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/argocd"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// OnListen reports a server's bound address (tests bind port 0).
type OnListen func(server string, addr net.Addr)

// Server names.
const (
	ServerPublic = "public"
	ServerAdmin  = "admin"
	// ServerV2 serves the /v2/ tree alone, the listener only the
	// Authentik gateway reaches.
	ServerV2 = "v2"
)

// start binds addr and serves srv in g until g's context ends.
func start(g *group, log *slog.Logger, name, addr string, srv *http.Server, grace time.Duration, onListen OnListen) error {
	ln, err := listen(addr)
	if err != nil {
		return fmt.Errorf("%s listener: %w", name, err)
	}
	if onListen != nil {
		onListen(name, ln.Addr())
	}
	g.Go(func(ctx context.Context) error { return serve(ctx, log, name, srv, ln, grace) })
	return nil
}

// Receiver runs the public webhook receiver and, on its own listener,
// the /v2/ API tree until ctx ends. It holds the receiver database role
// (it inserts deliveries and reads only their keys and both tracks'
// schema versions, and reads and edits project settings) and the webhook
// keys; no upstream API token and no Kubernetes right.
func Receiver(ctx context.Context, cfg config.Receiver, log *slog.Logger, onListen OnListen) error {
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	m := metrics.New()
	admin := &Admin{Store: s, Metrics: m}
	rc := &intake.Receiver{Inbox: s, Slots: intake.NewSlots(cfg.MaxInFlight, cfg.MaxInFlightBytes), Proxies: cfg.TrustedProxies,
		Metrics: m, Log: log,
		Deadline: cfg.RequestDeadline, Keys: intake.FileKeys(cfg.KeyFiles, func(src event.Source, err error) {
			log.Error("key file unreadable; refusing the source", "source", string(src), "error", err)
		})}
	mux := http.NewServeMux()
	mux.Handle(intake.Path, rc)
	mux.Handle(intake.PathV1, rc)
	v2 := http.NewServeMux()
	v2.Handle(apiv2.Prefix, v2API(cfg, s).Handler())
	public, v2Server := receiverServer(cfg, mux), receiverServer(cfg, v2)
	g := newGroup(ctx)
	if err := start(g, log, ServerAdmin, cfg.AdminAddr, adminServer(admin.Handler()), cfg.ShutdownGrace, onListen); err != nil {
		g.cancel()
		return err
	}
	for _, l := range []struct {
		name, addr string
		srv        *http.Server
	}{{ServerPublic, cfg.ListenAddr, public}, {ServerV2, cfg.V2ListenAddr, v2Server}} {
		if err := start(g, log, l.name, l.addr, l.srv, cfg.ShutdownGrace, onListen); err != nil {
			g.cancel()
			g.Wait() //nolint:errcheck // reporting the listener error
			return err
		}
	}
	g.Go(func(ctx context.Context) error {
		<-ctx.Done()
		admin.Drain()
		return nil
	})
	warnRemovedSettings(log, cfg.Deprecated)
	log.Info("receiver started", "sources", len(cfg.KeyFiles), "max_in_flight", cfg.MaxInFlight,
		"v2_settings", cfg.V2Owner != "")
	return g.Wait()
}

// workerReads is the MCP server's readers, all from the worker's store;
// argoCD reports whether post-merge steps may wait for an ArgoCD sync.
func workerReads(cfg config.Worker, s *store.Store, argoCD bool) mcp.Reads {
	return mcp.Reads{Store: s, Steps: s, Commands: s, Descriptions: s, Plans: s, Subtasks: s, RateLimits: s, Requests: s, Usage: s,
		StepRules:    mcp.StepRules{Allowlist: cfg.Routing.PostMergeSteps, ArgoCD: argoCD},
		Projects:     func(name string) bool { _, ok := cfg.Routing.ProjectNamed(name); return ok },
		ProjectNames: projectNames(cfg),
		ImageBuilds:  askImageBuilds(cfg, s), Roster: agentRoster(cfg, s), Images: s, Asks: s}
}

// projectNames are the configured projects' names, in the routing
// file's order.
func projectNames(cfg config.Worker) []string {
	out := make([]string, len(cfg.Routing.Projects))
	for i, p := range cfg.Routing.Projects {
		out[i] = p.Name
	}
	return out
}

// agentRoster is list_agents' configuration: the routing file, the
// dispatch configuration's purposes and choices (none without Kelos) and
// the settings in s.
func agentRoster(cfg config.Worker, s *store.Store) *mcp.Roster {
	r := &mcp.Roster{Routing: cfg.Routing, Settings: s}
	if cfg.Kelos == nil {
		return r
	}
	d := cfg.Kelos.Dispatch
	r.Purposes = map[string]string{}
	for name, v := range d.Variants {
		if v.Purpose != "" {
			r.Purposes[name] = v.Purpose
		}
	}
	r.Cores, r.Memory, r.DefaultCores, r.DefaultMemory = d.CoreChoices, d.MemoryChoices, d.DefaultCores, d.DefaultMemory
	return r
}

// askImageBuilds are the asks' image builds (submit_image_build): the
// catalogue, each project's configured repository and the store; nil
// while image builds are off (no catalogue).
func askImageBuilds(cfg config.Worker, s *store.Store) *mcp.ImageBuilds {
	if cfg.ImageBuilds.Catalog == nil {
		return nil
	}
	return &mcp.ImageBuilds{Catalog: cfg.ImageBuilds.Catalog, Store: s,
		Repository: func(project string) (string, bool) {
			p, ok := cfg.Routing.ProjectNamed(project)
			return p.Repository, ok && p.Repository != ""
		}}
}

// receiverServer serves h with the receiver's request bounds.
func receiverServer(cfg config.Receiver, h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: cfg.RequestDeadline,
		WriteTimeout: cfg.RequestDeadline + writeSlack, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes}
}

// Worker runs the inbox processor, the outbox and the periodic
// reconciler until ctx ends.
func Worker(ctx context.Context, cfg config.Worker, log *slog.Logger, onListen OnListen) error {
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := prepareWorkerStore(ctx, cfg, s, log); err != nil {
		return err
	}
	w, err := newWorkerParts(cfg, s, log)
	if err != nil {
		return err
	}
	return w.run(ctx, cfg, s, log, onListen)
}

// prepareWorkerStore brings the store's rows to what this worker reads
// before any loop starts.
func prepareWorkerStore(ctx context.Context, cfg config.Worker, s *store.Store, log *slog.Logger) error {
	if err := seedProjectSettings(ctx, cfg, s, log); err != nil {
		return err
	}
	if err := moveLabelledOpsTasks(ctx, cfg, s, log); err != nil {
		return err
	}
	return retireDiscussRows(ctx, s, log)
}

// workerParts are the clients, the processor and the executors one
// worker process shares between its loops.
type workerParts struct {
	m        *metrics.Metrics
	admin    *Admin
	projects *worker.Limiter
	k        *kelos.Client
	app      *githubapp.App
	github   upstream.GitHub
	keys     *mcp.Keyring
	proc     *worker.Processor
	builds   *buildqueue.Scheduler
	ex       map[action.Kind]worker.Executor
	syncs    *argocd.Syncs
}

// newWorkerParts builds the worker's clients and wires the processor to
// them.
func newWorkerParts(cfg config.Worker, s *store.Store, log *slog.Logger) (*workerParts, error) {
	w := &workerParts{m: metrics.New()}
	w.admin = &Admin{Store: s, Metrics: w.m}
	// One project limiter for the inbox and the outbox: the per-project
	// cap bounds all of a project's work in this process.
	w.projects = &worker.Limiter{Default: cfg.ProjectLimit}
	var err error
	if w.k, err = newKelos(cfg, w.m); err != nil {
		return nil, err
	}
	if w.app, w.github, err = gitHubAppAndReader(cfg, w.m); err != nil {
		return nil, err
	}
	if w.keys, err = mcpKeyring(cfg); err != nil {
		return nil, err
	}
	w.proc = processor(cfg, s, w.m, log, w.projects, w.github, w.keys)
	w.builds = imageBuildScheduler(cfg, s, w.k, w.github)
	w.ex = executors(cfg, s, w.k, w.app, w.m, log, w.github, w.keys)
	wireResolutionKick(w.ex, w.proc)
	wireImageBuildIntake(cfg, w.builds, s.ImageBuilds(), w.proc, w.github, w.ex)
	w.proc.State.Readiness = readinessReaders(cfg, w.k, w.app, s, w.github, s)
	w.proc.State.BaseUpdates = baseUpdateReader(cfg, w.app, s)
	if w.syncs, err = argoCDSyncs(cfg, w.github); err != nil {
		return nil, err
	}
	if w.syncs != nil {
		// A nil *Syncs in the interface would read with no client.
		w.proc.State.Syncs = w.syncs
	}
	return w, nil
}

// run starts the worker's servers and loops and waits for them to end.
func (w *workerParts) run(ctx context.Context, cfg config.Worker, s *store.Store, log *slog.Logger, onListen OnListen) error {
	g := newGroup(ctx)
	if err := w.startServers(g, cfg, s, log, onListen); err != nil {
		g.cancel()
		return err
	}
	w.startLoops(g, cfg, s, log)
	if err := startRunEvents(g, cfg, s, w.k, w.m, log); err != nil {
		g.cancel()
		return err
	}
	warnRemoved(log, cfg)
	warnNoWake(log, cfg)
	log.Info("worker started", "config", cfg.String())
	return g.Wait()
}

// startServers starts the admin and MCP servers.
func (w *workerParts) startServers(g *group, cfg config.Worker, s *store.Store, log *slog.Logger, onListen OnListen) error {
	if err := start(g, log, ServerAdmin, cfg.AdminAddr, adminServer(w.admin.Handler()), cfg.ShutdownGrace, onListen); err != nil {
		return err
	}
	g.Go(func(ctx context.Context) error {
		<-ctx.Done()
		w.admin.Drain()
		return nil
	})
	return startMCP(g, log, cfg, workerReads(cfg, s, w.syncs != nil), s, messageSource(s, w.k), w.keys, w.m, onListen)
}

// startLoops starts the inbox and outbox loops and the reconcilers.
func (w *workerParts) startLoops(g *group, cfg config.Worker, s *store.Store, log *slog.Logger) {
	// Before the inbox loop starts: it sets proc.Pushed.
	startConflictReconcile(g, cfg, s, w.github, w.m, log, w.proc)
	g.Go(func(ctx context.Context) error {
		worker.Loop(ctx, store.QueueInbox, cfg.ShutdownGrace, cfg.PollInterval, log, w.proc.Tick)
		return nil
	})
	out := outbox(cfg, s, w.m, log, w.projects, w.ex)
	g.Go(func(ctx context.Context) error {
		worker.LoopDrained(ctx, store.QueueActions, cfg.ShutdownGrace, cfg.PollInterval, log, out.Tick, out.Wait)
		return nil
	})
	rec := &worker.Reconciler{Store: s, BodyRetention: cfg.BodyRetention, DeadLetterRetention: cfg.DeadLetterRetention, SessionRetention: cfg.MCP.SessionRetention,
		Passes: passes(cfg, s, w.k, w.syncs, w.proc.State.Readiness.GitHub, w.m, log), Metrics: w.m, Log: log}
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ReconcileInterval, func(ctx context.Context) { rec.Once(ctx) }) //nolint:errcheck // logged and counted
		return nil
	})
	startGitHubReconcile(g, cfg, s, w.github, w.m, log)
	startRateLimits(g, cfg, s, w.app, w.github, log)
	startReadinessReconcile(g, cfg, s, w.github, w.m, log)
	startImageBuilds(g, cfg, s, w.k, w.builds, w.github, log)
	startBuilderProbes(g, cfg, s, log)
}

// warnRemovedSettings logs the removed settings a mode was started with
// and ignores, nothing when there are none.
func warnRemovedSettings(log *slog.Logger, names []string) {
	if len(names) > 0 {
		log.Warn("ignoring removed settings", "settings", names)
	}
}

// upstreamObserver counts and times upstream reads.
func upstreamObserver(m *metrics.Metrics) upstream.Observer {
	return func(provider, result string, d time.Duration) {
		m.Upstream.WithLabelValues(provider, result).Inc()
		m.UpstreamDuration.WithLabelValues(provider).Observe(d.Seconds())
	}
}

// gitHubAppAndReader loads the GitHub App and the GitHub reader that
// reads as it.
func gitHubAppAndReader(cfg config.Worker, m *metrics.Metrics) (*githubapp.App, upstream.GitHub, error) {
	app, err := newGitHubApp(cfg)
	if err != nil {
		return nil, upstream.GitHub{}, err
	}
	return app, githubReader(cfg, m, app), nil
}

// githubReader is the GET-only GitHub client, authorized by the App's
// read-only installation tokens (githubapp.Read), shared by the router
// and the reconciliation so the GitHub upstream limit bounds their reads
// together. Without an App (config requires one) it sends no credential.
func githubReader(cfg config.Worker, m *metrics.Metrics, app *githubapp.App) upstream.GitHub {
	c := &upstream.Client{Provider: upstream.ProviderGitHub, BaseURL: cfg.GitHubAPIURL,
		Headers: upstream.GitHubHeaders, HTTP: &http.Client{Timeout: cfg.UpstreamTimeout},
		Limit: upstream.NewLimit(cfg.UpstreamLimit[upstream.ProviderGitHub]), Observe: upstreamObserver(m)}
	if app != nil {
		c.Auth = upstream.GitHubAppAuth{App: app}
	}
	return upstream.GitHub{Client: c}
}

func processor(cfg config.Worker, s *store.Store, m *metrics.Metrics, log *slog.Logger, projects *worker.Limiter,
	github upstream.GitHub, keys *mcp.Keyring) *worker.Processor {
	p := &worker.Processor{
		Store: s, Router: route.Router{Config: cfg.Routing, Choices: resourceChoices(cfg),
			SiblingResolve: cfg.SiblingResolveOn()},
		State: worker.StateReader{Config: cfg.Routing, Tasks: worker.RowTasks{Config: cfg.Routing, Gordon: s},
			PRs: github, History: github,
			Thread:   transcript.Thread{Store: s, Service: cfg.Routing.Policy.ServiceUser},
			Branches: github, Reviews: github, TaskPRs: s, Defaults: s, Linked: s, Relations: s, Steps: s,
			PRFiles: s, Log: log, Drafts: s, Subtasks: s, Resources: s, Latest: s, Accounts: s, Plans: s, Planning: s},
		Owner: cfg.ID, Concurrency: cfg.Concurrency, LeaseTTL: cfg.LeaseTTL,
		MaxAttempts: cfg.MaxAttempts, Backoff: cfg.Backoff, Projects: projects,
		DeferDelay: cfg.DeferDelay, Metrics: m, Log: log,
	}
	if cfg.Kelos != nil {
		// A prompt's title, description and transcript are read from the
		// store.
		b := dispatch.Builder{Routing: cfg.Routing, Config: cfg.Kelos.Dispatch}
		if keys != nil {
			// A nil *Keyring in the interface would mint with no key.
			b.MCPTokens = keys
		}
		p.Tasks = dispatch.Preparer{Builder: b, Transcripts: s, Briefs: s}
	}
	return p
}

// outbox builds the action loop. Its provider limiter bounds writes; the
// upstream clients' limits bound reads, separately.
func outbox(cfg config.Worker, s *store.Store, m *metrics.Metrics, log *slog.Logger, projects *worker.Limiter,
	executors map[action.Kind]worker.Executor) *worker.Outbox {
	return &worker.Outbox{Store: s, Executors: executors, Owner: cfg.ID, Concurrency: cfg.Concurrency,
		LeaseTTL: cfg.LeaseTTL, MaxAttempts: cfg.MaxAttempts, Backoff: cfg.Backoff,
		Providers: actionProviders(cfg), Projects: projects,
		DeferDelay: cfg.DeferDelay, NoExecutorDelay: cfg.Backoff.Max, Metrics: m, Log: log}
}

// actionProviders limits outbox actions in flight per provider: the
// configured limit, and DefaultUpstreamLimit for a provider that has none
// (kelos), so no provider's writes are unbounded.
func actionProviders(cfg config.Worker) *worker.Limiter {
	return &worker.Limiter{Default: config.DefaultUpstreamLimit, Limits: cfg.UpstreamLimit}
}

// Migrate applies the schema migrations and grants the mode roles.
func Migrate(ctx context.Context, cfg config.Migrate, log *slog.Logger) error {
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	n, err := s.Migrate(ctx)
	if err != nil {
		return err
	}
	if err := s.Grant(ctx, store.Roles{Receiver: cfg.ReceiverRole, Worker: cfg.WorkerRole, Web: cfg.WebRole}); err != nil {
		return err
	}
	v, err := s.SchemaVersions(ctx)
	if err != nil {
		return err
	}
	indexed, err := s.SearchIndexed(ctx)
	if err != nil {
		return err
	}
	if !indexed {
		log.Warn("task search unindexed: the database lacks the pg_trgm extension, which the schema owner may not create", "index", store.SearchIndex)
	}
	log.Info("migrated", "applied", n, "version", v.V1, "version_v2", v.V2, "receiver_role", cfg.ReceiverRole, "worker_role", cfg.WorkerRole,
		"web_role", cfg.WebRole)
	return nil
}

// warnRemoved logs the removed settings and routing fields the worker
// was started with and ignores.
func warnRemoved(log *slog.Logger, cfg config.Worker) {
	warnRemovedSettings(log, cfg.Deprecated)
	if len(cfg.RemovedRouting) > 0 {
		log.Warn("ignoring removed routing fields", "fields", cfg.RemovedRouting)
	}
}

// warnNoWake logs a dispatch configuration without the wake templates:
// an agent waiting for its subtasks is then not woken (each wake posts
// its results and leaves the task waiting on the owner).
func warnNoWake(log *slog.Logger, cfg config.Worker) {
	if missing := cfg.MissingWakeTemplates(); len(missing) > 0 {
		log.Error("dispatch config lacks wake templates: an agent waiting for its subtasks is not woken, "+
			"its task waits on the owner", "families", missing)
	}
}

// resourceChoices are the names of the dispatch configuration's cores
// and memory choices, sorted: what a set-resources may name. A worker
// without Kelos has none.
func resourceChoices(cfg config.Worker) route.ResourceChoices {
	if cfg.Kelos == nil {
		return route.ResourceChoices{}
	}
	d := cfg.Kelos.Dispatch
	return route.ResourceChoices{Cores: slices.Sorted(maps.Keys(d.CoreChoices)),
		Memory: slices.Sorted(maps.Keys(d.MemoryChoices)), DefaultCores: d.DefaultCores, DefaultMemory: d.DefaultMemory}
}
