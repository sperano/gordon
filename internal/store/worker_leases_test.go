package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// leaseTTL is long enough that no lease of these tests expires on its own.
const leaseTTL = time.Hour

func acquire(t *testing.T, s *store.Store, owner string) (store.WorkerLease, bool) {
	t.Helper()
	l, held, err := s.AcquireWorkerLease(ctx, store.LeaseImageBuilds, owner, leaseTTL)
	if err != nil {
		t.Fatalf("AcquireWorkerLease(%s): %v", owner, err)
	}
	return l, held
}

// expireLease moves the lease's end into the past.
func expireLease(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE worker_leases SET lease_until = now() - interval '1 second'`)
}

// TestWorkerLeaseHasOneHolder: the first owner takes the lease, another
// is refused while it runs, the holder renews it with a new token, and
// once it expired another owner takes it.
func TestWorkerLeaseHasOneHolder(t *testing.T) {
	s, dbURL := storetest.Open(t)
	first, held := acquire(t, s, "worker-a")
	if !held || first.Name != store.LeaseImageBuilds || first.Token == "" {
		t.Fatalf("first acquire = %+v, %v; want held with a token", first, held)
	}
	if l, held := acquire(t, s, "worker-b"); held {
		t.Fatalf("another owner took a held lease: %+v", l)
	}
	renewed, held := acquire(t, s, "worker-a")
	if !held || renewed.Token == first.Token {
		t.Fatalf("renewal = %+v, %v; want held with a new token", renewed, held)
	}
	expireLease(t, dbURL)
	taken, held := acquire(t, s, "worker-b")
	if !held || taken.Token == renewed.Token {
		t.Fatalf("acquire of an expired lease = %+v, %v; want held with a new token", taken, held)
	}
	if _, held := acquire(t, s, "worker-a"); held {
		t.Fatal("the former holder took the lease back while another holds it")
	}
}

// TestWithImageBuildsFencedRefusesALostLease: fn runs and commits under
// the current token; under a replaced token or an expired lease it does
// not run and nothing is written.
func TestWithImageBuildsFencedRefusesALostLease(t *testing.T) {
	s, dbURL := storetest.Open(t)
	old, _ := acquire(t, s, "worker-a")
	current, _ := acquire(t, s, "worker-a")
	insert := func(l store.WorkerLease, id string) (bool, error) {
		ran := false
		err := s.WithImageBuildsFenced(ctx, l, func(ib store.ImageBuilds) error {
			ran = true
			return ib.Insert(ctx, buildRow(id, "app", store.BuildQueued, 0))
		})
		return ran, err
	}
	if ran, err := insert(current, "held"); !ran || err != nil {
		t.Fatalf("under the current token: ran %v, %v", ran, err)
	}
	if ran, err := insert(old, "replaced"); ran || !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("under a replaced token: ran %v, %v; want ErrLeaseLost before fn", ran, err)
	}
	expireLease(t, dbURL)
	if ran, err := insert(current, "expired"); ran || !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("under an expired lease: ran %v, %v; want ErrLeaseLost before fn", ran, err)
	}
	active, err := s.ImageBuilds().ListActive(ctx)
	if want := []string{"held"}; err != nil || !slices.Equal(buildIDs(active), want) {
		t.Fatalf("builds = %v, %v; want %v", buildIDs(active), err, want)
	}
}

// TestWithImageBuildsFencedHoldsTheLeaseRowUntilItEnds: while fn runs,
// the lease row is share-locked, so a takeover's update cannot take it
// before fn's writes commit; once the transaction ends it can.
func TestWithImageBuildsFencedHoldsTheLeaseRowUntilItEnds(t *testing.T) {
	s, dbURL := storetest.Open(t)
	l, _ := acquire(t, s, "worker-a")
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	const takeover = `SELECT 1 FROM worker_leases WHERE name = $1 FOR UPDATE NOWAIT`
	err = s.WithImageBuildsFenced(ctx, l, func(store.ImageBuilds) error {
		_, err := conn.Exec(ctx, takeover, store.LeaseImageBuilds)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != lockNotAvailable {
			t.Errorf("takeover during fn = %v, want lock_not_available", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithImageBuildsFenced = %v", err)
	}
	if _, err := conn.Exec(ctx, takeover, store.LeaseImageBuilds); err != nil {
		t.Fatalf("takeover after the commit = %v, want nil", err)
	}
}

// TestWithImageBuildsRollsBackOnError: fn's error undoes its writes.
func TestWithImageBuildsRollsBackOnError(t *testing.T) {
	s, _ := storetest.Open(t)
	refused := errors.New("refused")
	err := s.WithImageBuilds(ctx, func(ib store.ImageBuilds) error {
		if err := ib.Insert(ctx, buildRow("gone", "app", store.BuildQueued, 0)); err != nil {
			return err
		}
		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("WithImageBuilds = %v, want %v", err, refused)
	}
	if _, err := s.ImageBuilds().Get(ctx, "gone"); !errors.Is(err, store.ErrBuildNotFound) {
		t.Fatalf("Get after the rollback = %v, want ErrBuildNotFound", err)
	}
}

// TestGrantImageBuilds: the worker writes the builds and takes the lease,
// the web role reads the builds and writes neither.
func TestGrantImageBuilds(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	l, held, err := ws.AcquireWorkerLease(ctx, store.LeaseImageBuilds, "worker-a", leaseTTL)
	if err != nil || !held {
		t.Fatalf("worker AcquireWorkerLease = %v, %v", held, err)
	}
	b := buildRow("b1", "app", store.BuildQueued, 0)
	err = ws.WithImageBuildsFenced(ctx, l, func(ib store.ImageBuilds) error {
		if err := ib.Insert(ctx, b); err != nil {
			return err
		}
		b.State, b.Reason = store.BuildWaiting, "missing required checks: test"
		return ib.Update(ctx, b)
	})
	if err != nil {
		t.Fatalf("worker insert and update: %v", err)
	}
	webStore, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer webStore.Close()
	if got, err := webStore.ImageBuilds().Get(ctx, "b1"); err != nil || got.State != store.BuildWaiting {
		t.Fatalf("web Get = %+v, %v; want the worker's waiting row", got, err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{`UPDATE image_builds SET reason = 'x'`, `DELETE FROM image_builds`,
		`SELECT 1 FROM worker_leases`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	for _, q := range []string{`DELETE FROM image_builds`, `UPDATE image_builds SET image = 'x'`,
		`DELETE FROM worker_leases`, `UPDATE worker_leases SET name = 'x'`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	if err := ws.ReleaseWorkerLease(ctx, store.LeaseImageBuilds, "worker-a"); err != nil {
		t.Fatalf("worker ReleaseWorkerLease: %v", err)
	}
	if _, held := acquire(t, ws, "worker-b"); !held {
		t.Fatal("the worker's release left its lease held")
	}
}

// TestReleaseWorkerLeaseHandsItOver: a release by another owner leaves
// the lease held; its holder's release lets another owner take it at
// once, and refuses the holder's fenced writes from then on.
func TestReleaseWorkerLeaseHandsItOver(t *testing.T) {
	s, _ := storetest.Open(t)
	l, _ := acquire(t, s, "worker-a")
	if err := s.ReleaseWorkerLease(ctx, store.LeaseImageBuilds, "worker-b"); err != nil {
		t.Fatal(err)
	}
	if _, held := acquire(t, s, "worker-b"); held {
		t.Fatal("another owner's release freed the lease")
	}
	if err := s.ReleaseWorkerLease(ctx, store.LeaseImageBuilds, "worker-a"); err != nil {
		t.Fatal(err)
	}
	err := s.WithImageBuildsFenced(ctx, l, func(store.ImageBuilds) error { return nil })
	if !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("fenced write after the release = %v, want ErrLeaseLost", err)
	}
	if taken, held := acquire(t, s, "worker-b"); !held || taken.Token == l.Token {
		t.Fatalf("acquire after the release = %+v, %v; want held with a new token", taken, held)
	}
}
