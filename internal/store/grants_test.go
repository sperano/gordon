package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const rolePassword = "test-password"

// role creates a login role for the test and drops it afterwards.
func role(t *testing.T, dbURL string) string {
	t.Helper()
	name := "gordon_role_" + storetest.Random(t)
	storetest.Exec(t, dbURL, "CREATE ROLE "+name+" LOGIN PASSWORD '"+rolePassword+"'")
	t.Cleanup(func() {
		admin := storetest.AdminURL(t)
		conn, err := pgx.Connect(ctx, dbURL)
		if err == nil {
			conn.Exec(ctx, "DROP OWNED BY "+name) //nolint:errcheck // best effort
			conn.Close(ctx)
		}
		storetest.Exec(t, admin, "DROP ROLE IF EXISTS "+name)
	})
	return name
}

// insufficientPrivilege is the SQLSTATE of a refused privilege, the same
// whatever the server's message language.
const insufficientPrivilege = "42501"

func denied(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == insufficientPrivilege
}

func TestGrantReceiverInsertsOnly(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	receiver := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if _, dup, err := rs.Accept(ctx, delivery("k")); err != nil || dup {
		t.Fatalf("receiver Accept = %v, %v; want a new row", dup, err)
	}
	if _, dup, err := rs.Accept(ctx, delivery("k")); err != nil || !dup {
		t.Fatalf("receiver duplicate Accept = %v, %v; want dup", dup, err)
	}
	signed := delivery("k2")
	signed.BodyDigest = []byte("digest")
	if _, dup, err := rs.Accept(ctx, signed); err != nil || dup {
		t.Fatalf("receiver Accept with a digest = %v, %v; want a new row", dup, err)
	}
	signed.DeliveryKey = "k3"
	if _, dup, err := rs.Accept(ctx, signed); err != nil || !dup {
		t.Fatalf("receiver Accept of the same body under a new key = %v, %v; want dup", dup, err)
	}
	if v, err := rs.SchemaVersions(ctx); err != nil || v != store.LatestVersions() {
		t.Fatalf("receiver SchemaVersions = %+v, %v; want %+v", v, err, store.LatestVersions())
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, state) VALUES ('vikunja', 'k4', 'done')`); !denied(err) {
		t.Fatalf("receiver INSERT of a bookkeeping column = %v, want permission denied", err)
	}
	if _, err := rs.Claim(ctx, "receiver", 1, testTTL); !denied(err) {
		t.Fatalf("receiver Claim = %v, want permission denied", err)
	}
	if _, err := rs.QueueStats(ctx, 0); !denied(err) {
		t.Fatalf("receiver QueueStats = %v, want permission denied", err)
	}
	if led := rs.Ledger(ctx); led.HandledRequest("x") || !denied(led.Err) {
		t.Fatalf("receiver ledger read = %v, want permission denied", led.Err)
	}
}

func TestGrantWorkerCannotChangeSchemaOrDelete(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	// Production db-init removes PostgreSQL 14's PUBLIC CREATE default.
	storetest.Exec(t, dbURL, "REVOKE CREATE ON SCHEMA public FROM PUBLIC")
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	accept(t, owner, "k")
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	it := claimOne(t, ws, "w")
	if _, err := ws.Complete(ctx, it.Lease, dispatch()); err != nil {
		t.Fatalf("worker Complete: %v", err)
	}
	if _, err := ws.ClaimActions(ctx, "w", 1, testTTL); err != nil {
		t.Fatalf("worker ClaimActions: %v", err)
	}
	if v, err := ws.SchemaVersions(ctx); err != nil || v != store.LatestVersions() {
		t.Fatalf("worker SchemaVersions = %+v, %v; want %+v", v, err, store.LatestVersions())
	}
	if _, err := ws.Migrate(ctx); !denied(err) {
		t.Fatalf("worker Migrate = %v, want permission denied", err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE TABLE worker_schema_change (id integer)"); !denied(err) {
		t.Fatalf("worker CREATE TABLE = %v, want permission denied", err)
	}
	if _, err := conn.Exec(ctx, "DELETE FROM requests"); !denied(err) {
		t.Fatalf("worker DELETE = %v, want permission denied", err)
	}
	// The worker queues its own synthetic deliveries, never a body digest
	// (the receiver's duplicate check of signed GitHub bodies): a row the
	// insert policy admits, so only the column grant refuses it.
	if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body, body_digest)
		VALUES ('task', 'forged', '', 'task/updated', '', '{"`+store.SyntheticHeader+`": "requeue"}', '\x7b7d', '\x00')`); !denied(err) {
		t.Fatalf("worker inbox INSERT of a body digest = %v, want permission denied", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('task', 'synthetic', '', 'task/updated', '', '{"X-Gordon-Synthetic": "requeue"}', '\x7b7d')`); err != nil {
		t.Fatalf("worker synthetic inbox INSERT = %v, want allowed", err)
	}
	// vikunja is no source any more: a previous release's synthetic task
	// update is refused.
	if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('vikunja', 'old-synthetic', '', 'vikunja/task.updated', '', '{"X-Gordon-Synthetic": "requeue"}', '\x7b7d')`); !denied(err) {
		t.Fatalf("worker synthetic inbox INSERT under the vikunja source = %v, want denied", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE inbox SET source = 'github'`); !denied(err) {
		t.Fatalf("worker update of a delivery column = %v, want permission denied", err)
	}
}

func TestGrantWorkerMaintainsTheInbox(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	accept(t, owner, "retry")
	accept(t, owner, "fail")
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.Retry(ctx, claimOne(t, ws, "w").Lease, 0, "state"); err != nil {
		t.Fatalf("worker Retry: %v", err)
	}
	if err := ws.Fail(ctx, claimOne(t, ws, "w").Lease, "last"); err != nil {
		t.Fatalf("worker Fail: %v", err)
	}
	if _, _, err := ws.ExpireLeases(ctx); err != nil {
		t.Fatalf("worker ExpireLeases: %v", err)
	}
	if _, err := ws.PruneBodies(ctx, 0); err != nil {
		t.Fatalf("worker PruneBodies: %v", err)
	}
}

func TestGrantRefusesOneRoleForBoth(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	shared := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: shared, Worker: shared}); !errors.Is(err, store.ErrSameRole) {
		t.Fatalf("Grant with one role for both = %v, want ErrSameRole", err)
	}
}

func TestGrantReusedWorkerRoleAsReceiverKeepsNoWorkerRight(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: reused}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Grant(ctx, store.Roles{Receiver: reused}); err != nil {
		t.Fatal(err)
	}
	accept(t, owner, "k")
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if _, dup, err := rs.Accept(ctx, delivery("new")); err != nil || dup {
		t.Fatalf("receiver Accept = %v, %v; want a new row", dup, err)
	}
	if _, err := rs.Claim(ctx, "receiver", 1, testTTL); !denied(err) {
		t.Fatalf("former worker's inbox Claim = %v, want permission denied", err)
	}
	if _, err := rs.ClaimActions(ctx, "receiver", 1, testTTL); !denied(err) {
		t.Fatalf("former worker's ClaimActions = %v, want permission denied", err)
	}
	if led := rs.Ledger(ctx); led.HandledRequest("x") || !denied(led.Err) {
		t.Fatalf("former worker's ledger read = %v, want permission denied", led.Err)
	}
}

func TestGrantReusedReceiverRoleAsWorkerCannotInsertDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: reused}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Grant(ctx, store.Roles{Worker: reused}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, _, err := ws.Accept(ctx, delivery("forged")); !denied(err) {
		t.Fatalf("former receiver's Accept = %v, want permission denied", err)
	}
}

func TestGrantWorkerUpdatesOnlyMutableColumns(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	accept(t, owner, "k1")
	if _, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, submitOnly()); err != nil {
		t.Fatalf("worker Complete: %v", err)
	}
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished'`)
	acceptRequest(t, owner, "k2", "vikunja/comment/2")
	if got, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, submitOnly()); err != nil || got.Outcome != route.Dispatch {
		t.Fatalf("worker rerun of a finished run = %s, %v; want dispatch", got.Outcome, err)
	}
	claimed, err := ws.ClaimActions(ctx, "w", 1, testTTL)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("worker ClaimActions = %d, %v; want one", len(claimed), err)
	}
	if err := ws.ActionDone(ctx, claimed[0].Lease); err != nil {
		t.Fatalf("worker ActionDone: %v", err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`UPDATE decisions SET outcome = 'ignored'`,
		`UPDATE actions SET target = 'github/x'`,
		`UPDATE runs SET name = 'other'`,
		`UPDATE requests SET inbox_id = inbox_id`,
		`DELETE FROM runs`,
		`UPDATE doing_entries SET task_id = task_id`,
		`DELETE FROM doing_entries`,
		`UPDATE task_labels SET title = 'x'`,
		`UPDATE project_settings SET concurrency_slots = 0`,
		`UPDATE agent_subtasks SET title = 'x'`,
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
}

func TestGrantWorkerDispatchRights(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	id := acceptRequest(t, owner, "k1", "vikunja/comment/1")
	if _, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, withTask("p")); err != nil {
		t.Fatalf("worker Complete with a Task: %v", err)
	}
	if _, err := ws.RunToSubmit(ctx, runName); err != nil {
		t.Fatalf("worker RunToSubmit: %v", err)
	}
	if err := ws.RunSubmitted(ctx, runName, id, "u", "Running"); err != nil {
		t.Fatalf("worker RunSubmitted: %v", err)
	}
	if _, err := ws.ObservedRuns(ctx, 1); err != nil {
		t.Fatalf("worker ObservedRuns: %v", err)
	}
	if _, err := ws.ObserveRun(ctx, runName, id, false, ""); err != nil {
		t.Fatalf("worker ObserveRun: %v", err)
	}
	if _, err := ws.PruneTasks(ctx, 0); err != nil {
		t.Fatalf("worker PruneTasks: %v", err)
	}
}

// TestGrantWorkerInsertsOnlySyntheticDeliveries: the row policy refuses
// a worker insert of a delivery without the synthetic header, or of
// another source than Vikunja, GitHub and commands; the receiver and the
// worker's own synthetic deliveries (requeues, the Vikunja and GitHub
// reconciliations, its start commands) are unaffected.
func TestGrantWorkerInsertsOnlySyntheticDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	syn, err := store.TaskUpdate(7, 3, event.Synthetic{Reconcile: "x"})
	if err != nil {
		t.Fatal(err)
	}
	github := syn
	github.Source, github.DeliveryKey, github.Headers = event.SourceGitHub, "forged-github", map[string]string{"X-Test": "1"}
	unmarked := syn
	unmarked.DeliveryKey, unmarked.Headers = "forged-unmarked", map[string]string{"X-Test": "1"}
	internal := syn
	internal.Source, internal.DeliveryKey = event.SourceImageBuild, "forged-image-build"
	start, err := store.StartCommand(event.Command{Key: store.StartKey("k"), Task: 41, Name: event.CommandStart, Chain: 40})
	if err != nil {
		t.Fatal(err)
	}
	command := start
	command.DeliveryKey, command.Headers = "forged-command", map[string]string{"X-Test": "1"}
	for name, d := range map[string]store.Delivery{"unmarked github": github, "no synthetic header": unmarked,
		"synthetic image-build": internal, "unmarked command": command} {
		if _, err := ws.Enqueue(ctx, []store.Delivery{d}); !denied(err) {
			t.Errorf("worker insert of a %s delivery = %v, want permission denied", name, err)
		}
	}
	ghSyn, err := store.GitHubSynthetic("pull_request", "gordon-reconcile/sperano/vigie/closed/4", map[string]any{
		"action": "closed", "repository": map[string]any{"full_name": "sperano/vigie"},
		"pull_request": map[string]any{"number": 4, "merged": true}})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{syn, ghSyn, start}); err != nil || n != 3 {
		t.Fatalf("worker synthetic Enqueue = %d, %v; want 3 stored", n, err)
	}
	if queued, err := ws.Queued(ctx, start.DeliveryKey); err != nil || !queued {
		t.Fatalf("worker Queued = %v, %v; want the start found", queued, err)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if _, dup, err := rs.Accept(ctx, delivery("k")); err != nil || dup {
		t.Fatalf("receiver Accept under the row policies = %v, %v; want a new row", dup, err)
	}
	if _, err := ws.Claim(ctx, "w", 2, testTTL); err != nil {
		t.Fatalf("worker Claim under the row policies: %v", err)
	}
}

// forgedDeliveries are a GitHub and a Vikunja delivery without the
// synthetic header, both of which the worker insert policy refuses.
func forgedDeliveries(t *testing.T) map[string]store.Delivery {
	t.Helper()
	syn, err := store.TaskUpdate(7, 3, event.Synthetic{Reconcile: "x"})
	if err != nil {
		t.Fatal(err)
	}
	github := syn
	github.Source, github.DeliveryKey, github.Headers = event.SourceGitHub, "forged-github", map[string]string{"X-Test": "1"}
	unmarked := syn
	unmarked.DeliveryKey, unmarked.Headers = "forged-unmarked", map[string]string{"X-Test": "1"}
	return map[string]store.Delivery{"github": github, "no synthetic header": unmarked}
}

// assertWorkerRestricted fails unless every forged delivery the worker
// role inserts is refused.
func assertWorkerRestricted(t *testing.T, dbURL, worker string) {
	t.Helper()
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for name, d := range forgedDeliveries(t) {
		if _, err := ws.Enqueue(ctx, []store.Delivery{d}); !denied(err) {
			t.Errorf("worker %s insert of a %s delivery = %v, want permission denied", worker, name, err)
		}
	}
}

// TestGrantWithoutAWorkerKeepsTheInsertPolicy: a later Grant of only a
// receiver (a migrate run without GORDON_WORKER_ROLE) or of nothing
// leaves the worker's insert check in place.
func TestGrantWithoutAWorkerKeepsTheInsertPolicy(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	for _, r := range []store.Roles{{Worker: worker}, {Receiver: receiver}, {}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	assertWorkerRestricted(t, dbURL, worker)
}

// TestGrantNewWorkerKeepsTheFormerWorkerRestricted: a former worker keeps
// its INSERT grant, so a Grant of another worker role restricts both.
func TestGrantNewWorkerKeepsTheFormerWorkerRestricted(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	former, worker := role(t, dbURL), role(t, dbURL)
	for _, w := range []string{former, worker} {
		if err := owner.Grant(ctx, store.Roles{Worker: w}); err != nil {
			t.Fatal(err)
		}
	}
	assertWorkerRestricted(t, dbURL, former)
	assertWorkerRestricted(t, dbURL, worker)
}

// TestGrantWorkerRoleReusedAsReceiverAcceptsWebhooks: a worker role
// granted the receiver mode leaves the insert policy, so it can store a
// GitHub webhook, while the new worker stays restricted.
func TestGrantWorkerRoleReusedAsReceiverAcceptsWebhooks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: reused}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Grant(ctx, store.Roles{Receiver: reused, Worker: worker}); err != nil {
		t.Fatal(err)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	webhook := delivery("k")
	webhook.Source = event.SourceGitHub
	if _, dup, err := rs.Accept(ctx, webhook); err != nil || dup {
		t.Fatalf("former worker's receiver Accept of a GitHub webhook = %v, %v; want a new row", dup, err)
	}
	assertWorkerRestricted(t, dbURL, worker)
}

const (
	// lockPollInterval and lockPollLimit bound the wait for the Grants
	// to queue on the lock the test holds.
	lockPollInterval = 10 * time.Millisecond
	lockPollLimit    = 500
	// concurrentGrants is the number of Grants racing on the policy.
	concurrentGrants = 2
)

// TestConcurrentGrantsKeepEveryWorkerRestricted: two Grants of different
// workers serialize on the migration lock, so the later one rebuilds the
// insert policy from the set the earlier one wrote and both stay covered.
func TestConcurrentGrantsKeepEveryWorkerRestricted(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	workers := []string{role(t, dbURL), role(t, dbURL)}
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", store.MigrationLockKey); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, len(workers))
	for _, w := range workers {
		go func() { errs <- owner.Grant(ctx, store.Roles{Worker: w}) }()
	}
	waitForLockWaiters(t, holder, errs)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", store.MigrationLockKey); err != nil {
		t.Fatal(err)
	}
	for range workers {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent Grant: %v", err)
		}
	}
	for _, w := range workers {
		assertWorkerRestricted(t, dbURL, w)
	}
}

// waitForLockWaiters returns once concurrentGrants sessions wait on the
// migration lock, failing if a Grant returns first or none queue in time.
func waitForLockWaiters(t *testing.T, conn *pgx.Conn, errs <-chan error) {
	t.Helper()
	const waiting = `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`
	for range lockPollLimit {
		select {
		case err := <-errs:
			t.Fatalf("Grant returned (%v) while the migration lock was held", err)
		default:
		}
		var n int
		if err := conn.QueryRow(ctx, waiting).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == concurrentGrants {
			return
		}
		time.Sleep(lockPollInterval)
	}
	t.Fatalf("Grants never queued on the migration lock")
}

// TestGrantWorkerSyncsTasks: the worker writes, closes and reads task
// rows, fills an unset description, edits one as an ask's
// edit_description does (recorded in the transcript as the ask agent's),
// changes their status, and replaces their relations, but never
// changes a row's ids, deletes a task or rewrites a relation; the receiver reads only a task's
// ids (TestTranscriptGrants), no other column and no relation.
func TestGrantWorkerSyncsTasks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	rows := []store.TaskRow{taskRow(1, store.StatusRunning), taskRow(2, store.StatusBacklog)}
	rows[0].Description = store.FillDescription("<p>Spec</p>")
	parent := []store.TaskRelation{{Task: 1, Kind: store.RelationParent, Other: 2}}
	if _, err := ws.SeedTasks(ctx, rows, parent); err != nil {
		t.Fatalf("worker SyncTasks: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = 1 AND description = '<p>Spec</p>'
		AND description_format = 'html'`); n != 1 {
		t.Fatalf("%d rows with the description the worker's sync filled, want 1", n)
	}
	rows[0].Title, rows[0].Cores, rows[0].Memory = "Renamed", "cores:8", "memory:16"
	if n, err := ws.SeedTasks(ctx, rows, nil); n != 1 || err != nil {
		t.Fatalf("worker SyncTasks of a change, choices filled and a removed relation = %d, %v", n, err)
	}
	if r, err := ws.TaskResources(ctx, 1); err != nil || r != (route.Resources{Cores: "cores:8", Memory: "memory:16"}) {
		t.Fatalf("worker TaskResources = %+v, %v; want the choices filled", r, err)
	}
	if n, err := ws.CloseSeeded(ctx, []int64{1}, store.StatusDone); n != 1 || err != nil {
		t.Fatalf("worker CloseSeeded = %d, %v", n, err)
	}
	if _, err := ws.SeedTasks(ctx, rows, parent); err != nil {
		t.Fatalf("worker SyncTasks: %v", err)
	}
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(7, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	id := accept(t, owner, "k")
	running := route.Decision{StatusChange: &route.StatusChange{TaskID: 7, Status: route.StatusRunning}}
	if _, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, running); err != nil {
		t.Fatalf("worker Complete of a status change: %v", err)
	}
	if err := ws.ChangeRunStatus(ctx, "", id, route.StatusChange{TaskID: 2, Status: route.StatusWaitingOnYou}); err != nil {
		t.Fatalf("worker ChangeRunStatus: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE (id, status) IN ((7, 'running'), (2, 'waiting_on_you'))`); n != 2 {
		t.Fatalf("%d rows changed by the worker's status writes, want 2", n)
	}
	if err := ws.SetFixSuggestions(ctx, 2, false); err != nil {
		t.Fatalf("worker SetFixSuggestions: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = 2 AND NOT flag_fix_suggestions`); n != 1 {
		t.Fatalf("%d rows with the flag cleared by the worker, want 1", n)
	}
	if _, err := ws.WithSetAgent(ctx, "task/2", "set-agent:task/2:gpt-sol:k", 2, "gpt-sol",
		func(context.Context) error { return nil }); err != nil {
		t.Fatalf("worker WithSetAgent: %v", err)
	}
	if agent, err := ws.TaskAgent(ctx, 2); err != nil || agent != "gpt-sol" {
		t.Fatalf("worker TaskAgent = %q, %v; want gpt-sol", agent, err)
	}
	if _, err := ws.SetResources(ctx, "task/2", "set-resources:task/2:k", 2,
		route.Resources{Cores: "cores-8", Memory: "16Gi"}); err != nil {
		t.Fatalf("worker SetResources: %v", err)
	}
	if r, err := ws.TaskResources(ctx, 2); err != nil || r != (route.Resources{Cores: "cores-8", Memory: "16Gi"}) {
		t.Fatalf("worker TaskResources = %+v, %v; want cores-8 16Gi", r, err)
	}
	if _, err := ws.SetAccount(ctx, "task/2", "set-account:task/2:primary:k", 2, "primary"); err != nil {
		t.Fatalf("worker SetAccount: %v", err)
	}
	if account, err := ws.TaskAccount(ctx, 2); err != nil || account != "primary" {
		t.Fatalf("worker TaskAccount = %q, %v; want primary", account, err)
	}
	// Task 2 left the backlog above, which locks its description: the
	// edit goes to task 8, still in the backlog.
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(8, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	gid := int64(count(t, dbURL, `SELECT id FROM tasks WHERE id = 8`))
	if changed, err := ws.EditTaskDescription(ctx, gid, "Ask *edit*", "claude-opus"); err != nil || !changed {
		t.Fatalf("worker EditTaskDescription = %v, %v; want changed", changed, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = 8 AND description = 'Ask *edit*'
		AND description_format = 'markdown' AND description_edited_by = 'claude-opus'
		AND description_edited_at IS NOT NULL`); n != 1 {
		t.Fatalf("%d rows with the worker's description edit, want 1", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE task_key = 8 AND kind = 'command'
		AND detail = $1 AND author = 'claude-opus' AND body = 'Ask *edit*'`, store.DescriptionEditDetail); n != 1 {
		t.Fatalf("%d transcript entries of the worker's description edit, want 1", n)
	}
	if _, err := ws.WithMoveTask(ctx, "task/2", "move-task:task/2:142:k", 2, "dummy",
		func(context.Context) error { return nil }); err != nil {
		t.Fatalf("worker WithMoveTask: %v", err)
	}
	if project, err := ws.TaskProject(ctx, 2); err != nil || project != "dummy" {
		t.Fatalf("worker TaskProject = %q, %v; want dummy", project, err)
	}
	accept(t, owner, "k-delete")
	deleted := route.Decision{StatusChange: &route.StatusChange{TaskID: 2, Status: route.StatusWontDo,
		From: route.OpenStatuses, Delete: true}}
	if _, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, deleted); err != nil {
		t.Fatalf("worker Complete of a delete: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = 2 AND deleted_at IS NOT NULL`); n != 1 {
		t.Fatalf("%d rows deleted by the worker's delete, want 1", n)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`UPDATE tasks SET id = DEFAULT`,
		`UPDATE tasks SET created_at = now()`,
		`DELETE FROM tasks`,
		`UPDATE task_relations SET kind = 'related'`,
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	for _, q := range []string{`SELECT updated_at FROM tasks`, `SELECT 1 FROM task_relations`} {
		if _, err := rconn.Exec(ctx, q); !denied(err) {
			t.Errorf("receiver %s = %v, want permission denied", q, err)
		}
	}
}

// TestGrantReceiverServesTasks: the receiver reads a task's status
// columns and stores a command, and still writes no task.
func TestGrantReceiverServesTasks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusQueued)}, nil); err != nil {
		t.Fatal(err)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if got, err := rs.TaskByID(ctx, transcriptTask); err != nil || got.Status != store.StatusQueued {
		t.Fatalf("receiver TaskByID = %+v, %v; want the queued row", got, err)
	}
	raw, err := json.Marshal(event.Command{Key: "k", Task: transcriptTask, Name: event.CommandStart})
	if err != nil {
		t.Fatal(err)
	}
	c := store.Delivery{Source: event.SourceCommand, DeliveryKey: "command/task/5/k", RequestKey: "command/task/5/k",
		Kind: event.CommandTask, Body: raw}
	if _, dup, err := rs.Accept(ctx, c); err != nil || dup {
		t.Fatalf("receiver Accept(command) = %v, %v; want stored", dup, err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE tasks SET status = 'done'`); !denied(err) {
		t.Errorf("receiver UPDATE tasks = %v, want permission denied", err)
	}
}

// TestGrantRevokesOnEveryTable: the tables a role's grants are revoked on
// are every table the migrations create.
func TestGrantRevokesOnEveryTable(t *testing.T) {
	_, dbURL := storetest.Open(t)
	var tables []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(tablename::text ORDER BY tablename) FROM pg_tables
		WHERE schemaname = current_schema()`, nil, &tables)
	got := slices.Sorted(slices.Values(store.GordonTables))
	if !slices.Equal(got, tables) {
		t.Fatalf("revoked on %v, schema has %v", got, tables)
	}
}
