package buildqueue

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// Tx is the builds table as one locked transaction sees it;
// store.ImageBuilds implements it.
type Tx interface {
	// Insert stores a new build: store.ErrBuildExists for a taken id,
	// store.ErrBuildConflict for a broken queue invariant.
	Insert(ctx context.Context, b store.ImageBuild) error
	// Update writes every mutable column: store.ErrBuildNotFound,
	// store.ErrBuildConflict.
	Update(ctx context.Context, b store.ImageBuild) error
	// FindRequest returns the row with id, else the row that merged id.
	FindRequest(ctx context.Context, id string) (store.ImageBuild, error)
	// ListActive returns the queued, waiting and running builds, by
	// created_at then id.
	ListActive(ctx context.Context) ([]store.ImageBuild, error)
	// ListRecentFinished returns each key's perKey latest finished builds,
	// by key then newest first.
	ListRecentFinished(ctx context.Context, perKey int) ([]store.ImageBuild, error)
	// LastBuilt returns the key's latest finished build in
	// store.BuiltStates; store.ErrBuildNotFound without one.
	LastBuilt(ctx context.Context, image, environment string) (store.ImageBuild, error)
	// FindCancelled returns the key's latest cancelled build of sha;
	// store.ErrBuildNotFound without one.
	FindCancelled(ctx context.Context, image, environment, sha string) (store.ImageBuild, error)
}

// Store is the durable state the scheduler reads and writes; PG adapts
// *store.Store to it.
type Store interface {
	// Locked runs fn in a transaction holding the image build lock,
	// committed when fn returns nil.
	Locked(ctx context.Context, fn func(Tx) error) error
	// Fenced is Locked refusing with store.ErrLeaseLost, before fn runs,
	// when l no longer holds its lease.
	Fenced(ctx context.Context, l store.WorkerLease, fn func(Tx) error) error
	// AcquireLease takes the scheduler's worker lease for owner until ttl
	// from now; held is false when another owner holds it.
	AcquireLease(ctx context.Context, owner string, ttl time.Duration) (l store.WorkerLease, held bool, err error)
	// ReleaseLease ends owner's hold of the scheduler's worker lease; a
	// lease another owner holds stays.
	ReleaseLease(ctx context.Context, owner string) error
}

// PG is the scheduler's Store over Gordon's database.
type PG struct{ Store *store.Store }

// Locked runs fn in store.WithImageBuilds.
func (p PG) Locked(ctx context.Context, fn func(Tx) error) error {
	return p.Store.WithImageBuilds(ctx, func(ib store.ImageBuilds) error { return fn(ib) })
}

// Fenced runs fn in store.WithImageBuildsFenced.
func (p PG) Fenced(ctx context.Context, l store.WorkerLease, fn func(Tx) error) error {
	return p.Store.WithImageBuildsFenced(ctx, l, func(ib store.ImageBuilds) error { return fn(ib) })
}

// AcquireLease takes store.LeaseImageBuilds.
func (p PG) AcquireLease(ctx context.Context, owner string, ttl time.Duration) (store.WorkerLease, bool, error) {
	return p.Store.AcquireWorkerLease(ctx, store.LeaseImageBuilds, owner, ttl)
}

// ReleaseLease releases store.LeaseImageBuilds.
func (p PG) ReleaseLease(ctx context.Context, owner string) error {
	return p.Store.ReleaseWorkerLease(ctx, store.LeaseImageBuilds, owner)
}
