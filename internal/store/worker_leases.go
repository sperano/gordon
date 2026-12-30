package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// LeaseImageBuilds names the image build scheduler's lease in
// worker_leases.
const LeaseImageBuilds = "image-builds"

// imageBuildLock is the text whose hash keys the transaction-scoped
// advisory lock every image build transaction takes: it serializes the
// scheduler's reads and writes across worker replicas, as fonderie's
// mutex did in its one process.
const imageBuildLock = "gordon/image-builds"

// WorkerLease is a held worker_leases row: its name and the token that
// fences the writes made under it.
type WorkerLease struct {
	Name  string
	Token string
}

// AcquireWorkerLease takes the lease name for owner until ttl from now,
// with a new token, when it is free, expired or already owner's; held is
// false when another owner holds it unexpired.
func (s *Store) AcquireWorkerLease(ctx context.Context, name, owner string, ttl time.Duration) (WorkerLease, bool, error) {
	var token string
	err := s.pool.QueryRow(ctx, `INSERT INTO worker_leases AS l (name, owner, token, lease_until)
			VALUES ($1, $2, gen_random_uuid(), now() + make_interval(secs => $3))
		ON CONFLICT (name) DO UPDATE SET owner = EXCLUDED.owner, token = EXCLUDED.token,
			lease_until = EXCLUDED.lease_until
			WHERE l.owner = EXCLUDED.owner OR l.lease_until < now()
		RETURNING token::text`, name, owner, ttl.Seconds()).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkerLease{}, false, nil
	}
	if err != nil {
		return WorkerLease{}, false, err
	}
	return WorkerLease{Name: name, Token: token}, true, nil
}

// ReleaseWorkerLease ends owner's hold of the lease name at once (a
// worker shutting down), so another replica takes it on its next tick
// rather than once it expires; a lease another owner holds stays. A
// write still fenced by it (WithImageBuildsFenced) holds the row share
// locked, so the release waits for it to commit, and a fenced write that
// starts after the release is refused.
func (s *Store) ReleaseWorkerLease(ctx context.Context, name, owner string) error {
	_, err := s.pool.Exec(ctx, `UPDATE worker_leases SET lease_until = now() - make_interval(secs => $3)
		WHERE name = $1 AND owner = $2 AND lease_until > now()`, name, owner, releasedLeaseAge.Seconds())
	return err
}

// releasedLeaseAge is how far in the past a released lease expired: any
// later transaction's now() finds it expired (AcquireWorkerLease).
const releasedLeaseAge = time.Second

// WithImageBuilds runs fn in a transaction holding the image build lock;
// fn's error rolls it back.
func (s *Store) WithImageBuilds(ctx context.Context, fn func(ImageBuilds) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", imageBuildLock); err != nil {
			return err
		}
		return fn(ImageBuilds{q: tx})
	})
}

// WithImageBuildsFenced is WithImageBuilds under lease l: once the lock
// is held it refuses with ErrLeaseLost, writing nothing, when l's token
// no longer holds the lease or the lease expired. Otherwise it keeps the
// lease row share-locked until the transaction ends, so no other owner
// takes the lease (AcquireWorkerLease waits) before fn's writes commit.
func (s *Store) WithImageBuildsFenced(ctx context.Context, l WorkerLease, fn func(ImageBuilds) error) error {
	return s.WithImageBuilds(ctx, func(ib ImageBuilds) error {
		var one int
		err := ib.q.QueryRow(ctx, `SELECT 1 FROM worker_leases
			WHERE name = $1 AND token = $2::uuid AND lease_until > clock_timestamp()
			FOR SHARE`, l.Name, l.Token).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLeaseLost
		}
		if err != nil {
			return err
		}
		return fn(ib)
	})
}
