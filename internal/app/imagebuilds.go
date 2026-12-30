package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrun"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// errNoTaskTemplate and errNoKelosAPI refuse a build Task while the
// worker has no Task template, or a template and no Kelos API: the
// scheduler then leaves a claimed build queued with this reason.
var (
	errNoTaskTemplate = errors.New("image build Tasks are not wired: no task template")
	errNoKelosAPI     = errors.New("image build Tasks are not wired: no Kelos API")
)

// unwiredBuilds is the scheduler's Runner without a Task template or
// Kelos API: it refuses every call with err, so the scheduler starts
// nothing.
type unwiredBuilds struct {
	err error
}

func (u unwiredBuilds) Start(context.Context, store.ImageBuild) (buildqueue.Task, error) {
	return buildqueue.Task{}, u.err
}

func (u unwiredBuilds) Stop(context.Context, store.ImageBuild, string) error {
	return u.err
}

// CheckRunReader reads the latest check run of each name on a commit
// (upstream.GitHub.LatestCheckRuns).
type CheckRunReader interface {
	LatestCheckRuns(ctx context.Context, repo, sha string) ([]upstream.CheckRun, error)
}

// buildChecks is the scheduler's Heads: the required checks of a
// branch-head build, read with the GitHub App.
type buildChecks struct{ github CheckRunReader }

func (c buildChecks) Checks(ctx context.Context, repository, sha string) ([]buildqueue.CheckRun, error) {
	runs, err := c.github.LatestCheckRuns(ctx, repository, sha)
	if err != nil {
		return nil, err
	}
	out := make([]buildqueue.CheckRun, len(runs))
	for i, r := range runs {
		out[i] = buildqueue.CheckRun{Name: r.Name, Status: r.Status, Conclusion: r.Conclusion}
	}
	return out, nil
}

// wallClock is the scheduler's clock in the worker.
type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

// buildTasksOn reports whether the worker creates build Tasks: image
// builds on, a Task template of some artifact and the Kelos API. A build
// of an artifact without a template is refused by the Runner's Start.
func buildTasksOn(cfg config.Worker, k *kelos.Client) bool {
	return cfg.ImageBuilds.Catalog != nil && cfg.ImageBuilds.Templates.Any() && k != nil
}

// unwiredReason is why buildTasksOn is false with a catalogue: no Task
// template, or no Kelos API.
func unwiredReason(cfg config.Worker) error {
	if !cfg.ImageBuilds.Templates.Any() {
		return errNoTaskTemplate
	}
	return errNoKelosAPI
}

// buildRunner is the scheduler's Runner: the outbox's, in the Tasks'
// namespace, starting the builds of the artifacts with a template.
func buildRunner(cfg config.Worker, s *store.Store) buildrun.Runner {
	return buildrun.Runner{Queue: s, Namespace: route.KelosNamespace, Templates: cfg.ImageBuilds.Templates}
}

// imageBuildScheduler is the image build scheduler over s, under the
// worker's lease (its id, GORDON_LEASE_TTL), creating build Tasks through
// the outbox when buildTasksOn (and then holding a key while a Task of
// its builds still runs) and reading check runs through checks; nil
// while the catalogue is unset (image builds off).
func imageBuildScheduler(cfg config.Worker, s *store.Store, k *kelos.Client,
	checks CheckRunReader) *buildqueue.Scheduler {
	ib := cfg.ImageBuilds
	if ib.Catalog == nil {
		return nil
	}
	var runner buildqueue.Runner = unwiredBuilds{err: unwiredReason(cfg)}
	opts := []buildqueue.Option{buildqueue.WithBackoff(ib.Backoff), buildqueue.WithMaxRunning(ib.MaxRunning),
		buildqueue.WithLease(buildqueue.Lease{Owner: cfg.ID, TTL: cfg.LeaseTTL})}
	if buildTasksOn(cfg, k) {
		runner = buildRunner(cfg, s)
		opts = append(opts, buildqueue.WithLiveTasks(buildrun.LiveTasks{Kelos: k}))
	}
	return buildqueue.New(buildqueue.PG{Store: s}, runner, buildChecks{checks}, ib.Catalog, wallClock{}, opts...)
}

// wireImageBuildIntake makes the router route pushes and signed
// image-build requests against the catalogue, reading a push's net
// change through changes, and a cancel-build's build through builds, and
// registers the executors that queue the builds it decides on sched and
// cancel those the owner cancels; nothing while image builds are off.
func wireImageBuildIntake(cfg config.Worker, sched *buildqueue.Scheduler, builds worker.BuildReader, proc *worker.Processor,
	changes worker.PushChangeReader, executors map[action.Kind]worker.Executor) {
	if sched == nil {
		return
	}
	proc.Router.Builds, proc.State.Builds = cfg.ImageBuilds.Catalog, cfg.ImageBuilds.Catalog
	proc.State.Changes = changes
	executors[action.QueueImageBuild] = buildintake.Executor{Queue: sched}
	executors[action.CancelImageBuild] = buildintake.CancelExecutor{Queue: sched}
	proc.State.ImageBuilds = builds
}

// buildObserver follows the build Tasks for sched; nil unless
// buildTasksOn.
func buildObserver(cfg config.Worker, s *store.Store, k *kelos.Client, sched *buildqueue.Scheduler,
	log *slog.Logger) *buildrun.Observer {
	if sched == nil || !buildTasksOn(cfg, k) {
		return nil
	}
	return &buildrun.Observer{Builds: s.ImageBuilds(), Actions: s, Kelos: k, Completer: sched,
		Runner: buildRunner(cfg, s), Deadlines: cfg.ImageBuilds.Templates.Deadlines(), Now: time.Now, Log: log}
}

// buildExecutors adds the build Task writers to out when buildTasksOn.
func buildExecutors(out map[action.Kind]worker.Executor, cfg config.Worker, s *store.Store, k *kelos.Client) {
	if !buildTasksOn(cfg, k) {
		return
	}
	delay := cfg.ImageBuilds.TickInterval
	out[action.CreateBuildTask] = buildrun.Creator{Builds: s.ImageBuilds(), Kelos: k,
		Templates: cfg.ImageBuilds.Templates, Delay: delay}
	out[action.DeleteBuildTask] = buildrun.Deleter{Builds: s.ImageBuilds(), Kelos: k, Delay: delay}
}

// imageBuildTick observes the build Tasks (when obs is not nil), then
// runs one tick of sched, logging their errors unless ctx ended.
func imageBuildTick(sched *buildqueue.Scheduler, obs *buildrun.Observer, log *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		if obs != nil {
			if err := obs.Once(ctx); err != nil && ctx.Err() == nil {
				log.Warn("image build observation failed", "error", err)
			}
		}
		if err := sched.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("image build tick failed", "error", err)
		}
	}
}

// leaseReleaseTimeout bounds the release of the image build lease once
// the worker's context ended.
const leaseReleaseTimeout = 3 * time.Second

// releaseImageBuildLease hands the image build lease back once ctx (the
// worker's) ended and its last tick returned, logging a failed release
// (the lease then expires after GORDON_LEASE_TTL).
func releaseImageBuildLease(ctx context.Context, sched *buildqueue.Scheduler, log *slog.Logger) {
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), leaseReleaseTimeout)
	defer cancel()
	if err := sched.Release(release); err != nil {
		log.Warn("image build lease not released; it expires with its TTL", "error", err)
	}
}

// imageBuildReconcile runs one reconcile of r, logging its error unless
// ctx ended.
func imageBuildReconcile(r *buildintake.Reconciler, log *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		if err := r.Once(ctx); err != nil && ctx.Err() == nil {
			log.Warn("reconciling the image branch heads failed", "error", err)
		}
	}
}

// startImageBuilds runs, when image builds are on, the scheduler's tick
// (observing the build Tasks first when buildTasksOn) in g every
// GORDON_IMAGE_BUILD_TICK_INTERVAL and the reconcile ticker, reading
// branch heads through heads, at once and then every
// GORDON_IMAGE_BUILD_RECONCILE_INTERVAL.
func startImageBuilds(g *group, cfg config.Worker, s *store.Store, k *kelos.Client, sched *buildqueue.Scheduler,
	heads buildintake.Heads, log *slog.Logger) {
	if sched == nil {
		return
	}
	tlog := log.With("pass", "image-builds")
	tick := imageBuildTick(sched, buildObserver(cfg, s, k, sched, tlog), tlog)
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ImageBuilds.TickInterval, tick)
		releaseImageBuildLease(ctx, sched, tlog)
		return nil
	})
	rlog := log.With("pass", "image-build-reconcile")
	rec := &buildintake.Reconciler{Heads: heads, Queue: sched, Catalog: cfg.ImageBuilds.Catalog, Log: rlog}
	reconcile := imageBuildReconcile(rec, rlog)
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ImageBuilds.ReconcileInterval, reconcile)
		return nil
	})
}
