// Package buildqueuetest has doubles for the image build scheduler's
// dependencies other than its store (the tests run on PostgreSQL): a
// Runner, Heads, live Tasks and a Clock tests move by hand.
package buildqueuetest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/store"
)

// Clock is a clock tests move by hand.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock returns a clock at t.
func NewClock(t time.Time) *Clock { return &Clock{now: t} }

// Now returns the clock's time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward by d and returns the new time.
func (c *Clock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

// Runner records the Tasks it is asked to start and stop. A started Task
// is named TaskName(build id, attempt), with the UID TaskUID(build id,
// attempt).
type Runner struct {
	mu sync.Mutex
	// StartErr and StopErr, when set, fail every Start or Stop.
	StartErr, StopErr error
	Started           []store.ImageBuild
	Stopped           []string
	// StoppedBuilds are the builds each recorded Stop received, in
	// order.
	StoppedBuilds []store.ImageBuild
	// OnStart and OnStop, when set, run first in every Start or Stop,
	// without the fake's lock: a test acts there while the call is in
	// flight.
	OnStart func(b store.ImageBuild)
	OnStop  func(taskName string)
}

// TaskName is the name the fake gives a build's Task.
func TaskName(id string, attempt int) string { return fmt.Sprintf("img-%s-%d", id, attempt) }

// TaskUID is the UID the fake gives a build's Task.
func TaskUID(id string, attempt int) string { return fmt.Sprintf("uid-%s-%d", id, attempt) }

// Start records b and returns its Task, or StartErr. Like the API
// server, it refuses a context already done; one done while OnStart runs
// does not undo the Task.
func (r *Runner) Start(ctx context.Context, b store.ImageBuild) (buildqueue.Task, error) {
	if err := ctx.Err(); err != nil {
		return buildqueue.Task{}, err
	}
	if r.OnStart != nil {
		r.OnStart(b)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.StartErr != nil {
		return buildqueue.Task{}, r.StartErr
	}
	r.Started = append(r.Started, b)
	return buildqueue.Task{Name: TaskName(b.ID, b.Attempt), UID: TaskUID(b.ID, b.Attempt)}, nil
}

// Stop records taskName, or returns StopErr. It refuses a context already
// done.
func (r *Runner) Stop(ctx context.Context, b store.ImageBuild, taskName string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.OnStop != nil {
		r.OnStop(taskName)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.StopErr != nil {
		return r.StopErr
	}
	r.Stopped = append(r.Stopped, taskName)
	r.StoppedBuilds = append(r.StoppedBuilds, b)
	return nil
}

// StoppedAttempts lists "<build id>/<attempt>" of each recorded Stop's
// build, in order.
func (r *Runner) StoppedAttempts() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.StoppedBuilds))
	for i, b := range r.StoppedBuilds {
		out[i] = fmt.Sprintf("%s/%d", b.ID, b.Attempt)
	}
	return out
}

// StartedIDs lists the ids of the started builds, in order.
func (r *Runner) StartedIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, len(r.Started))
	for i, b := range r.Started {
		ids[i] = b.ID
	}
	return ids
}

// Heads answers Checks from Runs, by repository and SHA.
type Heads struct {
	mu   sync.Mutex
	Runs map[string][]buildqueue.CheckRun
	// Err, when set, fails every call.
	Err error
	// Calls counts the Checks calls.
	Calls int
	// OnChecks, when set, runs first in every Checks call, without the
	// fake's lock.
	OnChecks func(repository, sha string)
}

// NewHeads returns a fake with no check runs.
func NewHeads() *Heads { return &Heads{Runs: map[string][]buildqueue.CheckRun{}} }

// Set gives the commit sha of repository its check runs.
func (h *Heads) Set(repository, sha string, runs ...buildqueue.CheckRun) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Runs[repository+"@"+sha] = runs
}

// Checks returns the runs Set gave, or Err.
func (h *Heads) Checks(_ context.Context, repository, sha string) ([]buildqueue.CheckRun, error) {
	if h.OnChecks != nil {
		h.OnChecks(repository, sha)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Calls++
	if h.Err != nil {
		return nil, h.Err
	}
	return h.Runs[repository+"@"+sha], nil
}

// Tasks is a LiveTasks over the Tasks a test marks live: Run adds one,
// End ends it.
type Tasks struct {
	mu   sync.Mutex
	live []buildqueue.TaskRef
	// Err, when set, fails every Live.
	Err error
	// Calls counts the calls to Live.
	Calls int
}

// Run marks the Task name of build id live.
func (l *Tasks) Run(id, name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.live = append(l.live, buildqueue.TaskRef{BuildID: id, TaskName: name})
}

// End ends every live Task named name.
func (l *Tasks) End(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.live = slices.DeleteFunc(l.live, func(r buildqueue.TaskRef) bool { return r.TaskName == name })
}

// Live returns the live Tasks, in the order Run added them, or Err.
func (l *Tasks) Live(context.Context) ([]buildqueue.TaskRef, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Calls++
	if l.Err != nil {
		return nil, l.Err
	}
	return slices.Clone(l.live), nil
}
