package fonderie

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Status is how the relay last heard of fonderie.
type Status int

// The relay's statuses.
const (
	// Connecting: no snapshot and no failure yet (the mode just started).
	Connecting Status = iota
	// Up: the latest snapshot came from the stream's open connection, or
	// from State's one-shot queues read while still Connecting.
	Up
	// Down: the stream's last connection failed or ended, or State's
	// queues read failed, and no snapshot has come since. The snapshot
	// held, if any, is stale.
	Down
)

// State is what the relay knows of fonderie.
type State struct {
	Status Status
	// Snapshot is the latest one heard, kept while Down; nil before the
	// first. Never changed once shared.
	Snapshot *Snapshot
	// DownSince is when the relay went Down; zero otherwise.
	DownSince time.Time
}

// Relay follows fonderie's event stream for the web mode's lifetime,
// keeps the latest snapshot and tells its watchers of every change: a new
// snapshot, and the stream going down, so an open page can say "fonderie
// down" instead of keeping the last snapshot as if live.
type Relay struct {
	client *Client
	now    func() time.Time
	log    *slog.Logger

	mu    sync.Mutex
	state State
	// changed is closed, and replaced, at each change of state.
	changed chan struct{}
}

// NewRelay returns a relay reading c; now and log default to time.Now
// and a discarding logger.
func NewRelay(c *Client, now func() time.Time, log *slog.Logger) *Relay {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Relay{client: c, now: now, log: log, changed: make(chan struct{})}
}

// Run follows the event stream until ctx ends. Its only error is an
// unusable base URL (the configuration checks it first).
func (r *Relay) Run(ctx context.Context) error {
	snaps, err := r.client.Stream(ctx, r.fail)
	if err != nil {
		r.fail(err)
		return err
	}
	for snap := range snaps {
		r.record(snap)
	}
	return nil
}

// State is the relay's state. Before the stream's first snapshot or
// failure, it reads the queues once (GET /api/v1/queues), so a page
// loaded while the stream connects still gets them; that read's failure
// makes the relay Down, as the stream's would. Its answer applies only
// while the relay is still Connecting (the stream's news is newer), and
// a read cut short by ctx changes nothing.
func (r *Relay) State(ctx context.Context) State {
	if st := r.current(); st.Status != Connecting {
		return st
	}
	snap, err := r.client.Snapshot(ctx)
	if ctx.Err() != nil {
		return r.current()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Status == Connecting {
		if err != nil {
			r.down(err)
		} else {
			r.up(snap)
		}
	}
	return r.state
}

// Watch delivers the relay's state at once and after each change, until
// ctx ends, when the channel closes. A watcher slower than the changes
// gets the latest state, not a backlog.
func (r *Relay) Watch(ctx context.Context) <-chan State {
	out := make(chan State)
	go func() {
		defer close(out)
		for {
			r.mu.Lock()
			st, changed := r.state, r.changed
			r.mu.Unlock()
			select {
			case out <- st:
			case <-ctx.Done():
				return
			}
			select {
			case <-changed:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// Cancel cancels build id as actor (Client.Cancel).
func (r *Relay) Cancel(ctx context.Context, id, actor string) (CancelResult, error) {
	return r.client.Cancel(ctx, id, actor)
}

func (r *Relay) current() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// record makes a snapshot of the stream the latest, and the relay Up.
func (r *Relay) record(snap Snapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.up(snap)
}

// fail records a failed or ended stream connection.
func (r *Relay) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.down(err)
}

// up makes snap the latest snapshot and the relay Up; r.mu is held.
func (r *Relay) up(snap Snapshot) {
	r.state = State{Status: Up, Snapshot: &snap}
	r.notify()
}

// down logs err (it names fonderie's URL or the token file: never shown
// to a caller) and makes the relay Down, keeping its snapshot; a relay
// already Down stays down since then. r.mu is held.
func (r *Relay) down(err error) {
	r.log.Warn("fonderie unavailable", "error", err)
	if r.state.Status == Down {
		return
	}
	r.state = State{Status: Down, Snapshot: r.state.Snapshot, DownSince: r.now()}
	r.notify()
}

// notify wakes every watcher; r.mu is held.
func (r *Relay) notify() {
	close(r.changed)
	r.changed = make(chan struct{})
}
