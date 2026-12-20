// Package storetest gives tests a freshly migrated database of their own
// on the Postgres server named by GORDON_TEST_DATABASE_URL (a role that
// may create databases and roles), copied from a migrated template
// database the test processes share (template.go). Without it the test
// is skipped with that reason: scripts/test-postgres.sh starts a
// throwaway server and runs the whole suite against it.
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
)

// EnvURL names the admin connection URL of the test server.
const EnvURL = "GORDON_TEST_DATABASE_URL"

// nameBytes is the random part of a generated name, in bytes.
const nameBytes = 6

// testPrefix starts the name of every test's own database.
const testPrefix = "gordon_test_"

// AdminURL returns the test server's URL, skipping the test without one.
func AdminURL(t testing.TB) string {
	t.Helper()
	u := os.Getenv(EnvURL)
	if u == "" {
		t.Skip(EnvURL + " is unset: this test needs a Postgres server (run scripts/test-postgres.sh)")
	}
	return u
}

// Database creates an empty database and returns its URL; it is dropped
// when the test ends.
func Database(t testing.TB) string {
	t.Helper()
	return createDatabase(t, AdminURL(t), "")
}

// Open returns a store on a new migrated database: a copy of the
// process's template database (see template.go), or, when the template
// cannot be had, an empty database migrated from scratch.
func Open(t testing.TB) (*store.Store, string) {
	t.Helper()
	admin := AdminURL(t)
	dbURL, fromTemplate := migratedDatabase(t, admin)
	s, err := store.Open(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	applied, err := s.Migrate(context.Background())
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if fromTemplate && applied != 0 {
		t.Fatalf("template database lacked %d migrations", applied)
	}
	return s, dbURL
}

// migratedDatabase creates the test's database from the template and
// reports true, or creates an empty one (false) when the template cannot
// be built, saying why.
func migratedDatabase(t testing.TB, admin string) (string, bool) {
	t.Helper()
	tmpl, err := sharedTemplate(context.Background(), admin)
	if err != nil {
		t.Logf("no template database, migrating from scratch: %v", err)
		return createDatabase(t, admin, ""), false
	}
	return createDatabase(t, admin, tmpl.createOptions()), true
}

// createDatabase creates a uniquely named database with the CREATE
// DATABASE options in opts and returns its URL; it is dropped when the
// test ends.
func createDatabase(t testing.TB, admin, opts string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect to test server: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	name := testPrefix + Random(t)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name+opts); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() { dropDatabase(context.Background(), conn, name) })
	return WithDatabase(t, admin, name)
}

const (
	// sessionPoll is how often dropDatabase looks for the database's
	// sessions to be gone.
	sessionPoll = 2 * time.Millisecond
	// sessionWait bounds that wait; DROP ... WITH (FORCE) ends whatever
	// is left.
	sessionWait = 5 * time.Second
)

// endSessions tells the client sessions still on a database to end (as
// DROP ... WITH (FORCE) would) and counts them.
const endSessions = `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
WHERE datname = $1 AND backend_type = 'client backend'`

// dropDatabase drops name, best effort. A session ends a moment after
// it is told to (its client closed it, or it was terminated), and DROP
// DATABASE, finding one still there, waits for it in steps of 100 ms:
// ending them and waiting here in much shorter steps saves most of that
// on every test.
func dropDatabase(ctx context.Context, conn *pgx.Conn, name string) {
	for deadline := time.Now().Add(sessionWait); time.Now().Before(deadline); time.Sleep(sessionPoll) {
		var n int
		err := conn.QueryRow(ctx, endSessions, name).Scan(&n)
		if err != nil || n == 0 {
			break
		}
	}
	conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") //nolint:errcheck // best effort
}

// WithDatabase returns raw with its database (path) replaced.
func WithDatabase(t testing.TB, raw, name string) string {
	t.Helper()
	u, err := withDatabase(raw, name)
	if err != nil {
		t.Fatalf("parse %s: %v", EnvURL, err)
	}
	return u
}

func withDatabase(raw, name string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

// WithUser returns raw logging in as user with password.
func WithUser(t testing.TB, raw, user, password string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	u.User = url.UserPassword(user, password)
	return u.String()
}

// Exec runs SQL on the database at dbURL, for test setup only.
func Exec(t testing.TB, dbURL, sql string, args ...any) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// QueryRow scans one row of SQL on the database at dbURL into dest.
func QueryRow(t testing.TB, dbURL, sql string, args []any, dest ...any) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	if err := conn.QueryRow(context.Background(), sql, args...).Scan(dest...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Task makes sure the task of Gordon id id has a row: a task without one
// gets one in project, in the backlog, under that id. For test setup
// only: production rows take their id from the sequence.
func Task(t testing.TB, dbURL string, id int64, project string) {
	t.Helper()
	Exec(t, dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $1::bigint + $3::bigint, $2, '', 'backlog', 'do') ON CONFLICT (id) DO NOTHING`,
		id, project, StaleTaskKeyOffset)
}

// StaleTaskKeyOffset is added to a seeded task's id to give its
// task_key, which only the previous release reads: every task reference
// is the Gordon id, so a seeded row whose key equalled its id would let a
// query still reading task_key pass unnoticed.
const StaleTaskKeyOffset int64 = 1 << 40

// Random is a short random lowercase hex string for unique names.
func Random(t testing.TB) string {
	t.Helper()
	r, err := randomHex()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func randomHex() (string, error) {
	b := make([]byte, nameBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
