package runstream

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/podlog/contract"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Follow results, the run_stream_follows_total result label.
const (
	ResultEnded     = "ended"
	ResultError     = "error"
	ResultLeaseLost = "lease_lost"
	ResultStopped   = "stopped"
)

// Results are every follow result.
var Results = []string{ResultEnded, ResultError, ResultLeaseLost, ResultStopped}

// renewDivisor is how many lease renewals fit in one lease TTL.
const renewDivisor = 3

// releaseTimeout bounds the lease release after a follow, which runs
// even once the manager's context ended.
const releaseTimeout = 5 * time.Second

// Store is what the manager claims, renews, releases and prunes streams
// through.
type Store interface {
	Recorder
	ClaimRunStreams(ctx context.Context, c store.StreamClaim) ([]store.RunStream, error)
	WaitingRunStreams(ctx context.Context, priority []string) (map[string]store.StreamWait, error)
	RenewRunStream(ctx context.Context, l store.StreamLease, ttl time.Duration) error
	ReleaseRunStream(ctx context.Context, l store.StreamLease, wait time.Duration) error
	PruneRunStreams(ctx context.Context, retention time.Duration) (int64, error)
}

// prioritySlotDivisor sets the follower slots kept for the runs the
// owner waits on: one in this many (rounded down) is never taken by
// another stream, so a long pull-request run or a backfill cannot hold
// every follower while an implementation or a follow-up starts.
const prioritySlotDivisor = 4

// PriorityFamilies are the run families whose live runs are followed
// first: a task's agent runs, its follow-ups and its wakes, and an alert
// batch's triage run (run.TaskFamilies).
var PriorityFamilies = familyNames(run.TaskFamilies)

func familyNames(fs []run.Family) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = string(f)
	}
	return out
}

// Manager follows at most Max streams at once, each in its own
// goroutine, claimed by Tick, and deletes streams past Retention. The
// live runs of PriorityFamilies are claimed first, and Max /
// prioritySlotDivisor slots are theirs alone.
type Manager struct {
	Store    Store
	Follower *Follower
	// Owner names this worker on its leases.
	Owner string
	Max   int
	// RetryWait is how long a stream whose follow failed waits before it
	// is claimed again.
	RetryWait time.Duration
	Retention time.Duration
	// Builds, when set, records the build Tasks (fonderie's and Gordon's)
	// before each claim.
	Builds  *Builds
	Metrics *metrics.Metrics
	Log     *slog.Logger

	mu     sync.Mutex
	active int
	// others are the active follows of streams not of PriorityFamilies.
	others int
	wg     sync.WaitGroup
}

// Tick prunes the streams past their retention, records the build
// Tasks (when Builds is set), then claims streams for the free follower
// slots and follows each until it ends, fails or ctx ends, and last sets
// the waiting streams' gauges. Wait waits for the follows Tick started.
func (m *Manager) Tick(ctx context.Context) {
	if n, err := m.Store.PruneRunStreams(ctx, m.Retention); err != nil {
		m.Log.Warn("run stream prune failed", "error", err)
	} else {
		m.Metrics.RunStreamsPruned.Add(float64(n))
	}
	if m.Builds != nil {
		m.Builds.Discover(ctx)
	}
	m.claim(ctx)
	m.measure(ctx)
}

// claim claims streams for the free slots and starts their follows.
func (m *Manager) claim(ctx context.Context) {
	free, others := m.reserve()
	if free == 0 {
		return
	}
	claimed, err := m.Store.ClaimRunStreams(ctx, store.StreamClaim{Owner: m.Owner, Limit: free, Others: others,
		TTL: m.Follower.TTL, Priority: PriorityFamilies})
	m.unreserve(free-len(claimed), others-countOthers(claimed))
	if err != nil {
		m.Log.Warn("run stream claim failed", "error", err)
		return
	}
	for _, rs := range claimed {
		m.wg.Go(func() {
			defer m.unreserve(1, other(rs))
			m.follow(ctx, rs)
		})
	}
}

// measure sets the gauges of the streams waiting for a follower; a
// failed read leaves them as they were.
func (m *Manager) measure(ctx context.Context) {
	waiting, err := m.Store.WaitingRunStreams(ctx, PriorityFamilies)
	if err != nil {
		m.Log.Warn("run stream waiting read failed", "error", err)
		return
	}
	m.Metrics.SetWaitingRunStreams(waiting)
}

// Wait returns once every follow Tick started has returned.
func (m *Manager) Wait() { m.wg.Wait() }

// reserve takes every free slot and every one of them streams not of
// PriorityFamilies may take, and returns how many of each.
func (m *Manager) reserve() (free, others int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	free = max(m.Max-m.active, 0)
	others = min(max(m.Max-m.Max/prioritySlotDivisor-m.others, 0), free)
	m.active += free
	m.others += others
	return free, others
}

// unreserve gives n slots back, others of them taken by streams not of
// PriorityFamilies.
func (m *Manager) unreserve(n, others int) {
	m.mu.Lock()
	m.active -= n
	m.others -= others
	m.mu.Unlock()
}

// other is 1 for a stream not of PriorityFamilies, else 0.
func other(rs store.RunStream) int {
	if rs.Priority {
		return 0
	}
	return 1
}

// countOthers counts the streams not of PriorityFamilies.
func countOthers(streams []store.RunStream) int {
	n := 0
	for _, rs := range streams {
		n += other(rs)
	}
	return n
}

// follow follows rs while a heartbeat renews its lease, then gives the
// lease up: at once after a stop, after RetryWait after a failure; an
// ended stream's lease is already cleared, a lost one is not ours.
func (m *Manager) follow(ctx context.Context, rs store.RunStream) {
	fctx, cancel := context.WithCancel(ctx)
	beat := make(chan error, 1)
	go func() { beat <- m.heartbeat(fctx, cancel, rs.StreamLease) }()
	err := m.Follower.Follow(fctx, rs)
	cancel()
	if lost := <-beat; lost != nil && err != nil {
		err = lost
	}
	result := m.result(ctx, err)
	m.Metrics.RunStreamFollows.WithLabelValues(result).Inc()
	log := m.Log.With("run", rs.RunName, "task_uid", rs.TaskUID)
	switch result {
	case ResultEnded, ResultLeaseLost:
		return
	case ResultError:
		log.Warn("run stream follow failed", "error", err)
	}
	wait := m.RetryWait
	if result == ResultStopped {
		wait = 0
	}
	rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer rcancel()
	if err := m.Store.ReleaseRunStream(rctx, rs.StreamLease, wait); err != nil && !errors.Is(err, store.ErrLeaseLost) {
		log.Warn("run stream release failed", "error", err)
	}
}

// result names how a follow returned with err.
func (m *Manager) result(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return ResultEnded
	case errors.Is(err, store.ErrLeaseLost):
		return ResultLeaseLost
	case ctx.Err() != nil:
		return ResultStopped
	default:
		return ResultError
	}
}

// heartbeat renews the lease every TTL/renewDivisor until ctx ends; a
// lost lease cancels the follow and is returned.
func (m *Manager) heartbeat(ctx context.Context, cancel context.CancelFunc, l store.StreamLease) error {
	t := time.NewTicker(m.Follower.TTL / renewDivisor)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		err := m.Store.RenewRunStream(ctx, l, m.Follower.TTL)
		if errors.Is(err, store.ErrLeaseLost) {
			cancel()
			return err
		}
		if err != nil && ctx.Err() == nil {
			m.Log.Warn("run stream lease renewal failed", "task_uid", l.TaskUID, "error", err)
		}
	}
}

// Defaults of a worker's follows.
const (
	// ClaimInterval paces the claims of new streams (and the prune).
	ClaimInterval = 10 * time.Second
	// DefaultRetryWait is the wait after a failed follow.
	DefaultRetryWait = 30 * time.Second
)

// DefaultCaps are the stream hub's own per-run bounds.
var DefaultCaps = store.RunEventCaps{Events: contract.MaxEventsPerRun, Bytes: contract.MaxRunBytes}
