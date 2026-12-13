package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildintake"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// errBuildTasksUnwired refuses a build Task until the worker submits
// them through the outbox: the scheduler then leaves a claimed build
// queued with this reason.
var errBuildTasksUnwired = errors.New("image build Tasks are not wired yet")

// unwiredBuilds is the scheduler's Runner until the worker creates
// build Tasks: it refuses every call, so the scheduler starts nothing.
type unwiredBuilds struct{}

func (unwiredBuilds) Start(context.Context, store.ImageBuild) (buildqueue.Task, error) {
	return buildqueue.Task{}, errBuildTasksUnwired
}

func (unwiredBuilds) Stop(context.Context, string) error { return errBuildTasksUnwired }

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

// imageBuildScheduler is the image build scheduler over s, under the
// worker's lease (its id, GORDON_LEASE_TTL), reading check runs through
// checks; nil while the catalogue is unset (image builds off).
func imageBuildScheduler(cfg config.Worker, s *store.Store, checks CheckRunReader) *buildqueue.Scheduler {
	ib := cfg.ImageBuilds
	if ib.Catalog == nil {
		return nil
	}
	return buildqueue.New(buildqueue.PG{Store: s}, unwiredBuilds{}, buildChecks{checks}, ib.Catalog, wallClock{},
		buildqueue.WithBackoff(ib.Backoff), buildqueue.WithMaxRunning(ib.MaxRunning),
		buildqueue.WithLease(buildqueue.Lease{Owner: cfg.ID, TTL: cfg.LeaseTTL}))
}

// wireImageBuildIntake makes the router route pushes and signed
// image-build requests against the catalogue, reading a push's net
// change through changes, and registers the executor that queues the
// builds it decides on sched; nothing while image builds are off.
func wireImageBuildIntake(cfg config.Worker, sched *buildqueue.Scheduler, proc *worker.Processor,
	changes worker.PushChangeReader, executors map[action.Kind]worker.Executor) {
	if sched == nil {
		return
	}
	proc.Router.Builds, proc.State.Builds = cfg.ImageBuilds.Catalog, cfg.ImageBuilds.Catalog
	proc.State.Changes = changes
	executors[action.QueueImageBuild] = buildintake.Executor{Queue: sched}
}

// imageBuildTick runs one tick of sched, logging its error unless ctx
// ended.
func imageBuildTick(sched *buildqueue.Scheduler, log *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		if err := sched.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("image build tick failed", "error", err)
		}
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
// in g every GORDON_IMAGE_BUILD_TICK_INTERVAL and the reconcile ticker,
// reading branch heads through heads, at once and then every
// GORDON_IMAGE_BUILD_RECONCILE_INTERVAL.
func startImageBuilds(g *group, cfg config.Worker, sched *buildqueue.Scheduler, heads buildintake.Heads,
	log *slog.Logger) {
	if sched == nil {
		return
	}
	tick := imageBuildTick(sched, log.With("pass", "image-builds"))
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ImageBuilds.TickInterval, tick)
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
