package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// errBuildTasksUnwired refuses a build Task until the worker submits
// them through the outbox: the scheduler then leaves a claimed build
// queued with this reason.
var errBuildTasksUnwired = errors.New("image build Tasks are not wired yet")

// errBuildChecksUnwired refuses a check run read until the worker reads
// them from GitHub: a gated build then waits with this reason.
var errBuildChecksUnwired = errors.New("image build check runs are not wired yet")

// unwiredBuilds is the scheduler's Runner and Heads until the worker
// creates build Tasks and reads check runs: it refuses every call, so
// the scheduler has no external effect.
type unwiredBuilds struct{}

func (unwiredBuilds) Start(context.Context, store.ImageBuild) (buildqueue.Task, error) {
	return buildqueue.Task{}, errBuildTasksUnwired
}

func (unwiredBuilds) Stop(context.Context, string) error { return errBuildTasksUnwired }

func (unwiredBuilds) Checks(context.Context, string, string) ([]buildqueue.CheckRun, error) {
	return nil, errBuildChecksUnwired
}

// wallClock is the scheduler's clock in the worker.
type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

// imageBuildScheduler is the image build scheduler over s, under the
// worker's lease (its id, GORDON_LEASE_TTL); nil while the catalogue is
// unset (image builds off).
func imageBuildScheduler(cfg config.Worker, s *store.Store) *buildqueue.Scheduler {
	ib := cfg.ImageBuilds
	if ib.Catalog == nil {
		return nil
	}
	return buildqueue.New(buildqueue.PG{Store: s}, unwiredBuilds{}, unwiredBuilds{}, ib.Catalog, wallClock{},
		buildqueue.WithBackoff(ib.Backoff), buildqueue.WithMaxRunning(ib.MaxRunning),
		buildqueue.WithLease(buildqueue.Lease{Owner: cfg.ID, TTL: cfg.LeaseTTL}))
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

// startImageBuilds runs the image build scheduler's tick in g every
// GORDON_IMAGE_BUILD_TICK_INTERVAL, when image builds are on.
func startImageBuilds(g *group, cfg config.Worker, s *store.Store, log *slog.Logger) {
	sched := imageBuildScheduler(cfg, s)
	if sched == nil {
		return
	}
	tick := imageBuildTick(sched, log.With("pass", "image-builds"))
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ImageBuilds.TickInterval, tick)
		return nil
	})
}
