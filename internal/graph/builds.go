package graph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// FinishedPerKey is how many finished builds a queue shows, newest
// first (buildqueue.FinishedPerKey, which a test keeps equal).
const FinishedPerKey = 10

// MaxTaskNameBytes bounds a build Task's name: a Kubernetes object name,
// 63 bytes.
const MaxTaskNameBytes = 63

// BuildsPollInterval is how often the builds subscription reads the
// store again: the worker, another pod, signals no change.
const BuildsPollInterval = 5 * time.Second

var (
	// ErrBadBuildID refuses a build id that is no build request id.
	ErrBadBuildID = fmt.Errorf("a build id must be 1 to %d of a-z 0-9 -, starting and ending with a letter or digit",
		store.MaxBuildIDLength)
	// ErrBadTaskName refuses an empty or oversized build Task name.
	ErrBadTaskName = errors.New("a build task name must be 1 to 63 bytes")
)

// checkBuildID refuses an id that is no build request id.
func checkBuildID(id string) error {
	if !store.ValidBuildID(id) {
		return ErrBadBuildID
	}
	return nil
}

// buildOutput reads the stored stream of build Task name: nil when the
// store holds none.
func (r *Resolver) buildOutput(ctx context.Context, name string) (*RunStream, error) {
	if name == "" || len(name) > MaxTaskNameBytes {
		return nil, ErrBadTaskName
	}
	v, err := r.Store.BuildRunStream(ctx, name)
	if errors.Is(err, store.ErrNoRunStream) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := Stream(v)
	return &s, nil
}

// readBuild answers build(id): nil when no build has (or merged) id.
func (r *Resolver) readBuild(ctx context.Context, id string) (*Build, error) {
	if err := checkBuildID(id); err != nil {
		return nil, err
	}
	b, err := r.Store.ImageBuild(ctx, id)
	if errors.Is(err, store.ErrBuildNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return buildOf(b), nil
}

// readBuilds answers the builds query: one read of the store.
func (r *Resolver) readBuilds(ctx context.Context) (*Builds, error) {
	v, err := r.Store.BuildsView(ctx, FinishedPerKey)
	if err != nil {
		return nil, err
	}
	return &Builds{Snapshot: snapshotOf(v, r.now())}, nil
}

// watchBuilds answers the builds subscription: the builds now, then
// again at each tick of r's builds ticker when they changed, until ctx
// ends. A failed first read fails the subscription; a later one is
// skipped (the next tick reads again).
func (r *Resolver) watchBuilds(ctx context.Context) (<-chan *Builds, error) {
	first, err := r.readBuilds(ctx)
	if err != nil {
		return nil, err
	}
	ticks, stop := r.buildsTicker()
	out := make(chan *Builds, 1)
	out <- first
	go func() {
		defer stop()
		defer close(out)
		last := first.Snapshot
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticks:
			}
			b, err := r.readBuilds(ctx)
			if err != nil || sameSnapshot(last, b.Snapshot) {
				continue
			}
			last = b.Snapshot
			select {
			case out <- b:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// buildsTicker is r.BuildsTicker's, else a ticker of BuildsPollInterval.
func (r *Resolver) buildsTicker() (<-chan time.Time, func()) {
	if r.BuildsTicker != nil {
		return r.BuildsTicker()
	}
	t := time.NewTicker(BuildsPollInterval)
	return t.C, t.Stop
}

// sameSnapshot reports two snapshots equal but for when they were read.
func sameSnapshot(a, b *BuildSnapshot) bool {
	x, y := *a, *b
	x.GeneratedAt, y.GeneratedAt = time.Time{}, time.Time{}
	return reflect.DeepEqual(x, y)
}

// cancelBuild stores the owner's cancel-build of build id under the
// client's key.
func (r *Resolver) cancelBuild(ctx context.Context, id, key string) (*CancelBuildReceipt, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	if err := checkBuildID(id); err != nil {
		return nil, err
	}
	dup, err := r.accept(ctx, event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandCancelBuild, Build: id})
	if err != nil {
		return nil, err
	}
	return &CancelBuildReceipt{Build: id, Duplicate: dup}, nil
}

// cancelBuildOutcome is what the row of the cancelBuild stored under key
// says of it: RECORDED once the build is cancelled (the note its action
// leaves), WAITING before.
func (r *Resolver) cancelBuildOutcome(ctx context.Context, key string) (*CommandOutcome, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	c := event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandCancelBuild}
	return r.storedOutcome(ctx, c.DeliveryKey(), CommandStateWaiting)
}

// snapshotOf is v as the schema shows it, read at now: one queue per
// key holding builds, sorted by image then environment.
func snapshotOf(v store.BuildsView, now time.Time) *BuildSnapshot {
	out := &BuildSnapshot{GeneratedAt: now.UTC(), Builders: make([]Builder, 0, len(v.Builders))}
	for _, p := range v.Builders {
		out.Builders = append(out.Builders, Builder{Platform: p.Platform, Address: p.Address, State: p.State,
			Workers: p.Workers, CheckedAt: p.CheckedAt, Since: p.Since, Error: optional(p.Error)})
	}
	queues := map[[2]string]*BuildQueue{}
	get := func(b store.ImageBuild) *BuildQueue {
		k := [2]string{b.Image, b.Environment}
		q, ok := queues[k]
		if !ok {
			q = &BuildQueue{Image: b.Image, Environment: b.Environment, Pending: []Build{}, Finished: []Build{}}
			queues[k] = q
		}
		return q
	}
	withNode := func(b store.ImageBuild) *Build {
		out := buildOf(b)
		if node, ok := v.Nodes[b.TaskName]; ok {
			out.Node = &node
		}
		return out
	}
	for _, b := range v.Active {
		q := get(b)
		if b.State == store.BuildRunning {
			q.Running = withNode(b)
		} else {
			q.Pending = append(q.Pending, *withNode(b))
		}
	}
	for _, b := range v.Finished {
		q := get(b)
		q.Finished = append(q.Finished, *withNode(b))
	}
	out.Queues = make([]BuildQueue, 0, len(queues))
	for _, q := range queues {
		out.Queues = append(out.Queues, *q)
	}
	slices.SortFunc(out.Queues, func(a, b BuildQueue) int {
		return cmp.Or(cmp.Compare(a.Image, b.Image), cmp.Compare(a.Environment, b.Environment))
	})
	return out
}

// buildOf is a stored build as the schema shows it.
func buildOf(b store.ImageBuild) *Build {
	out := &Build{ID: b.ID, Image: b.Image, Environment: b.Environment, Artifact: string(b.Artifact),
		Kind: string(b.Kind), Ref: b.Ref,
		Branch: optional(b.Branch), Sha: optional(b.SHA), State: string(b.State), Reason: optional(b.Reason),
		RequestedBy: b.RequestedBy, Source: string(b.Source), Attempt: b.Attempt, TaskName: optional(b.TaskName),
		CreatedAt: b.CreatedAt, NotBefore: b.NotBefore, FirstSeenAt: b.FirstSeenAt, StartedAt: b.StartedAt,
		FinishedAt: b.FinishedAt, CancelledBy: optional(b.CancelledBy), MergedIds: nonNil(b.MergedIDs)}
	if len(b.Result) > 0 {
		out.Result = optional(string(b.Result))
	}
	return out
}

// nonNil is s, or an empty list for nil: the schema's lists are non-null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
