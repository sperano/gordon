package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrun"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// errNoTaskTemplate and errNoKelosAPI refuse a build Task while the
// worker has no Task template, or a template and no Kelos API: the
// scheduler then leaves a claimed build queued with this reason.
var (
	errNoTaskTemplate = errors.New("image build Tasks are not wired: no task template")
	errNoKelosAPI     = errors.New("image build Tasks are not wired: no Kelos API")
)

// errBuildChecksUnwired refuses a check run read until the worker reads
// them from GitHub: a gated build then waits with this reason.
var errBuildChecksUnwired = errors.New("image build check runs are not wired yet")

// unwiredBuilds is the scheduler's Runner without a Task template or
// Kelos API, refusing with err, and its Heads until the worker reads
// check runs: it refuses every call, so the scheduler has no external
// effect.
type unwiredBuilds struct {
	err error
}

func (u unwiredBuilds) Start(context.Context, store.ImageBuild) (buildqueue.Task, error) {
	return buildqueue.Task{}, u.err
}

func (u unwiredBuilds) Stop(context.Context, store.ImageBuild, string) error {
	return u.err
}

func (unwiredBuilds) Checks(context.Context, string, string) ([]buildqueue.CheckRun, error) {
	return nil, errBuildChecksUnwired
}

// wallClock is the scheduler's clock in the worker.
type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

// buildTasksOn reports whether the worker creates build Tasks: image
// builds on, a Task template and the Kelos API.
func buildTasksOn(cfg config.Worker, k *kelos.Client) bool {
	return cfg.ImageBuilds.Catalog != nil && cfg.ImageBuilds.Template != nil && k != nil
}

// unwiredReason is why buildTasksOn is false with a catalogue: no Task
// template, or no Kelos API.
func unwiredReason(cfg config.Worker) error {
	if cfg.ImageBuilds.Template == nil {
		return errNoTaskTemplate
	}
	return errNoKelosAPI
}

// buildRunner is the scheduler's Runner: the outbox's, in the Tasks'
// namespace.
func buildRunner(s *store.Store) buildrun.Runner {
	return buildrun.Runner{Queue: s, Namespace: route.KelosNamespace}
}

// imageBuildScheduler is the image build scheduler over s, under the
// worker's lease (its id, GORDON_LEASE_TTL), creating build Tasks through
// the outbox when buildTasksOn; nil while the catalogue is unset (image
// builds off).
func imageBuildScheduler(cfg config.Worker, s *store.Store, k *kelos.Client) *buildqueue.Scheduler {
	ib := cfg.ImageBuilds
	if ib.Catalog == nil {
		return nil
	}
	var runner buildqueue.Runner = unwiredBuilds{err: unwiredReason(cfg)}
	if buildTasksOn(cfg, k) {
		runner = buildRunner(s)
	}
	return buildqueue.New(buildqueue.PG{Store: s}, runner, unwiredBuilds{}, ib.Catalog, wallClock{},
		buildqueue.WithBackoff(ib.Backoff), buildqueue.WithMaxRunning(ib.MaxRunning),
		buildqueue.WithLease(buildqueue.Lease{Owner: cfg.ID, TTL: cfg.LeaseTTL}))
}

// buildObserver follows the build Tasks for sched; nil unless
// buildTasksOn.
func buildObserver(cfg config.Worker, s *store.Store, k *kelos.Client, sched *buildqueue.Scheduler,
	log *slog.Logger) *buildrun.Observer {
	if sched == nil || !buildTasksOn(cfg, k) {
		return nil
	}
	return &buildrun.Observer{Builds: s.ImageBuilds(), Actions: s, Kelos: k, Completer: sched, Runner: buildRunner(s),
		Deadline: cfg.ImageBuilds.Template.Deadline, Now: time.Now, Log: log}
}

// buildExecutors adds the build Task writers to out when buildTasksOn.
func buildExecutors(out map[action.Kind]worker.Executor, cfg config.Worker, s *store.Store, k *kelos.Client) {
	if !buildTasksOn(cfg, k) {
		return
	}
	delay := cfg.ImageBuilds.TickInterval
	out[action.CreateBuildTask] = buildrun.Creator{Builds: s.ImageBuilds(), Kelos: k,
		Template: cfg.ImageBuilds.Template, Delay: delay}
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

// startImageBuilds runs the image build scheduler's tick in g every
// GORDON_IMAGE_BUILD_TICK_INTERVAL, when image builds are on.
func startImageBuilds(g *group, cfg config.Worker, s *store.Store, k *kelos.Client, log *slog.Logger) {
	sched := imageBuildScheduler(cfg, s, k)
	if sched == nil {
		return
	}
	log = log.With("pass", "image-builds")
	tick := imageBuildTick(sched, buildObserver(cfg, s, k, sched, log), log)
	g.Go(func(ctx context.Context) error {
		worker.Every(ctx, cfg.ImageBuilds.TickInterval, tick)
		return nil
	})
}
