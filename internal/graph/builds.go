package graph

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/store"
)

// Fonderie is the web mode's relay of fonderie (*fonderie.Relay): the
// builds query, its subscription and cancelBuild.
type Fonderie interface {
	State(ctx context.Context) fonderie.State
	Watch(ctx context.Context) <-chan fonderie.State
	Cancel(ctx context.Context, id, actor string) (fonderie.CancelResult, error)
}

// MaxBuildIDBytes bounds a cancelled build's id: fonderie's are at most
// 30 bytes, a merged branch-head's a few more.
const MaxBuildIDBytes = 100

// MaxTaskNameBytes bounds a build Task's name: a Kubernetes object name,
// which fonderie cuts to 63 bytes.
const MaxTaskNameBytes = 63

var (
	// ErrBuildsOff refuses cancelBuild while the deployment configures no
	// fonderie.
	ErrBuildsOff = errors.New("fonderie is not configured")
	// ErrBadBuildID refuses an empty or oversized build id.
	ErrBadBuildID = errors.New("a build id must be 1 to 100 bytes")
	// ErrBadTaskName refuses an empty or oversized build Task name.
	ErrBadTaskName = errors.New("a build task name must be 1 to 63 bytes")
)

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

// readBuilds answers the builds query: OFF without a relay.
func (r *Resolver) readBuilds(ctx context.Context) *Builds {
	if r.Fonderie == nil {
		return offBuilds()
	}
	return buildsOf(r.Fonderie.State(ctx))
}

func offBuilds() *Builds { return &Builds{Status: BuildsStatusOff} }

// watchBuilds answers the builds subscription: the relay's states until
// ctx ends; one OFF answer without a relay.
func (r *Resolver) watchBuilds(ctx context.Context) <-chan *Builds {
	if r.Fonderie == nil {
		out := make(chan *Builds, 1)
		out <- offBuilds()
		close(out)
		return out
	}
	states := r.Fonderie.Watch(ctx)
	out := make(chan *Builds)
	go func() {
		defer close(out)
		for st := range states {
			select {
			case out <- buildsOf(st):
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// cancelBuild cancels build id as the caller.
func (r *Resolver) cancelBuild(ctx context.Context, id string) (*CancelBuildResult, error) {
	if r.Fonderie == nil {
		return nil, ErrBuildsOff
	}
	if id == "" || len(id) > MaxBuildIDBytes {
		return nil, ErrBadBuildID
	}
	res, err := r.Fonderie.Cancel(ctx, id, CallerOf(ctx).User)
	if err != nil {
		return nil, err
	}
	out := &CancelBuildResult{Outcome: cancelOutcomes[res.Outcome], Message: optional(res.Message),
		Problems: nonNil(res.Problems), State: optional(res.State)}
	if res.Build != nil {
		out.Build = buildOf(*res.Build)
	}
	return out, nil
}

var cancelOutcomes = map[fonderie.CancelOutcome]CancelBuildOutcome{
	fonderie.Cancelled:      CancelBuildOutcomeCancelled,
	fonderie.Invalid:        CancelBuildOutcomeInvalid,
	fonderie.NotFound:       CancelBuildOutcomeNotFound,
	fonderie.NotCancellable: CancelBuildOutcomeNotCancellable,
}

var buildsStatuses = map[fonderie.Status]BuildsStatus{
	fonderie.Connecting: BuildsStatusConnecting,
	fonderie.Up:         BuildsStatusUp,
	fonderie.Down:       BuildsStatusDown,
}

func buildsOf(st fonderie.State) *Builds {
	b := &Builds{Status: buildsStatuses[st.Status]}
	if !st.DownSince.IsZero() {
		b.DownSince = &st.DownSince
	}
	if st.Snapshot != nil {
		b.Snapshot = snapshotOf(*st.Snapshot)
	}
	return b
}

func snapshotOf(s fonderie.Snapshot) *BuildSnapshot {
	out := &BuildSnapshot{GeneratedAt: s.GeneratedAt, Queues: make([]BuildQueue, 0, len(s.Queues))}
	if s.Builders != nil {
		out.Builders = make([]Builder, 0, len(s.Builders))
		for _, b := range s.Builders {
			out.Builders = append(out.Builders, Builder{Platform: b.Platform, Address: b.Address, State: b.State,
				Workers: b.Workers, CheckedAt: b.CheckedAt, Since: b.Since, Error: optional(b.Error)})
		}
	}
	for _, q := range s.Queues {
		bq := BuildQueue{Image: q.Image, Environment: q.Environment, Pending: buildsOfList(q.Pending),
			Finished: buildsOfList(q.Finished)}
		if q.Running != nil {
			bq.Running = buildOf(*q.Running)
		}
		out.Queues = append(out.Queues, bq)
	}
	return out
}

func buildsOfList(in []fonderie.Build) []Build {
	out := make([]Build, 0, len(in))
	for _, b := range in {
		out = append(out, *buildOf(b))
	}
	return out
}

func buildOf(b fonderie.Build) *Build {
	out := &Build{ID: b.ID, Image: b.Image, Environment: b.Environment, Kind: b.Kind, Ref: b.Ref,
		Branch: optional(b.Branch), Sha: optional(b.SHA), State: b.State, Reason: optional(b.Reason),
		RequestedBy: b.RequestedBy, Source: b.Source, Attempt: b.Attempt, TaskName: optional(b.TaskName),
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
