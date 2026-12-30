// Package buildqueue is the image build scheduler (fonderie's queue
// moved into Gordon's worker): one FIFO queue per key (image,
// environment) over the store, at most one running build per key,
// branch-head requests coalesced into one pending row per key and branch,
// gated by the catalogue's required checks and, behind another build of
// their key, by a quiet window. A key also stays held while a Task of
// one of its builds has not ended though its row moved on (WithLiveTasks),
// so a build never runs beside an earlier one of its key. Across every
// key, at most a configured number of builds run at once
// (WithMaxRunning), so a merge touching many images does not flood the
// builders. It talks to
// neither Kubernetes nor GitHub: starting a build goes through a Runner,
// check runs through Heads. The store is the truth; the only state the
// scheduler keeps between calls is the requeues a start could not write,
// which the next ticks retry (see start). Its reads and writes of the builds run
// in transactions holding one lock (Store.Locked), which serializes them
// across worker replicas; the lease take (Store.AcquireLease) and the
// Runner and Heads calls run outside them.
// A tick claims builds only under the worker lease it holds (Tick), so a
// worker that lost it decides nothing.
package buildqueue

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/store"
)

// FinishedPerKey is how many finished builds a snapshot shows per key.
const FinishedPerKey = 10

// Runner starts and stops the Kelos Task of a build.
type Runner interface {
	// Start has the build's Task created, possibly after it returns, and
	// returns its name; the UID is empty while the creation is queued.
	Start(ctx context.Context, b store.ImageBuild) (Task, error)
	// Stop has taskName, the Task of b's attempt, deleted (a cancel, or
	// a Task no row owns), possibly after it returns.
	Stop(ctx context.Context, b store.ImageBuild, taskName string) error
}

// CheckRun is the latest check run of one name on a commit.
type CheckRun struct {
	Name string
	// Status is GitHub's: queued, in_progress, completed, ...
	Status string
	// Conclusion is set once Status is completed: success, failure, ...
	Conclusion string
}

// Heads reads GitHub: the check runs on a commit, the latest per name.
type Heads interface {
	Checks(ctx context.Context, repository, sha string) ([]CheckRun, error)
}

// Clock gives the time every decision uses.
type Clock interface {
	Now() time.Time
}

// Catalog is the part of *buildcatalog.Catalog the scheduler reads.
type Catalog interface {
	Lookup(image, environment string) (buildcatalog.Image, error)
	Images() []buildcatalog.Image
}

// Status is how a build's Task ended, as the runner reports it.
type Status string

const (
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusSuperseded Status = "superseded"
	StatusDeferred   Status = "deferred"
)

// finalStates maps a Task's end to the build's final state.
var finalStates = map[Status]store.BuildState{
	StatusSucceeded:  store.BuildSucceeded,
	StatusFailed:     store.BuildFailed,
	StatusSuperseded: store.BuildSuperseded,
	StatusDeferred:   store.BuildDeferred,
}

// Result is what Completed is told when a Task ends.
type Result struct {
	Status Status
	// TaskName is the Task that ended; when set and not the build's
	// current Task (a retried build's earlier attempt), Completed refuses
	// it with ErrNotRunning.
	TaskName string
	// Reason is the one-line cause shown with the build.
	Reason string
	// Detail is the runner's result JSON, stored as the build's result.
	Detail json.RawMessage
	// FailureClass is the runner's failureClass of a failure: empty when
	// it gave none (or a malformed one); FailureRegistryRateLimited,
	// FailureGitHubRateLimited and FailureGitHubUnreachable are the
	// classes the scheduler knows (Transient).
	FailureClass string
	// RetryAfter is the delay the runner reported before a retry may
	// work (retryAfterSeconds: the registry's Retry-After, or the time
	// left until GitHub's rate limit resets); nil when it gave none (or a
	// malformed one).
	RetryAfter *time.Duration
}

// Task names a build's Task: its UID is empty when the API did not give
// one.
type Task struct {
	Name string
	UID  string
}

// TaskRef is a build Task found at start-up.
type TaskRef struct {
	BuildID  string
	TaskName string
	TaskUID  string
}

// Reasons the scheduler records.
const (
	ReasonRetryExhausted = "retry-exhausted"
	ReasonTaskLost       = "task lost"
	ReasonCancelled      = "cancelled"
)

var (
	// ErrInvalidRequest refuses a Submit the scheduler cannot queue.
	ErrInvalidRequest = errors.New("invalid build request")
	// ErrNotCancellable refuses to cancel a finished build.
	ErrNotCancellable = errors.New("build is finished, it cannot be cancelled")
	// ErrNotRunning refuses a Completed for a build (or a Task) not
	// running.
	ErrNotRunning = errors.New("build is not running")
)

// Scheduler owns the queues. Its methods are safe for concurrent use,
// in one process or several: the store's lock serializes their reads and
// writes, never held across a Runner or Heads call.
type Scheduler struct {
	store   Store
	runner  Runner
	heads   Heads
	catalog Catalog
	clock   Clock
	// cleanupTimeout is startCleanupTimeout; tests shorten it.
	cleanupTimeout time.Duration
	backoff        Backoff
	// maxRunning caps the builds running at once, across every key.
	maxRunning int
	// live lists the build Tasks still running (WithLiveTasks); nil:
	// only the running rows hold their key.
	live LiveTasks
	// lease is the worker lease a tick claims under: its holder and how
	// long each tick takes it for.
	lease Lease
	// mu guards unreleased.
	mu sync.Mutex
	// unreleased holds, by build id, the requeues start could not write,
	// which the next ticks retry (retryReleases).
	unreleased map[string]pendingRelease
}

// New returns a scheduler over st.
func New(st Store, runner Runner, heads Heads, cat Catalog, clock Clock, opts ...Option) *Scheduler {
	s := &Scheduler{store: st, runner: runner, heads: heads, catalog: cat, clock: clock,
		cleanupTimeout: startCleanupTimeout, backoff: DefaultBackoff,
		maxRunning: DefaultMaxRunning, lease: Lease{Owner: DefaultLeaseOwner, TTL: DefaultLeaseTTL}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Release hands the scheduler's worker lease back when this worker stops
// ticking (its shutdown), so another replica's next tick schedules the
// builds instead of waiting for the lease to expire.
func (s *Scheduler) Release(ctx context.Context) error {
	return s.store.ReleaseLease(ctx, s.lease.Owner)
}

// Get returns the build a request id names: its own row, or the row that
// merged it. store.ErrBuildNotFound without one.
func (s *Scheduler) Get(ctx context.Context, id string) (store.ImageBuild, error) {
	var b store.ImageBuild
	err := s.store.Locked(ctx, func(tx Tx) error {
		var err error
		b, err = tx.FindRequest(ctx, id)
		return err
	})
	return b, err
}

// key is a queue's identity.
type key struct {
	image, environment string
}

func keyOf(b store.ImageBuild) key { return key{b.Image, b.Environment} }

func ptr(t time.Time) *time.Time { return &t }
