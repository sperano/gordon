// Package fonderietest gives tests a database holding fonderie's builds
// table, as fonderie's migrations 0001 to 0005 leave it, on the test
// Postgres server (storetest).
package fonderietest

import (
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
)

// Schema is fonderie's builds table after its migrations 0001 to 0005,
// in one statement each, its indexes left out (the import reads only).
const Schema = `CREATE TABLE builds (
    id           text        PRIMARY KEY CHECK (id ~ '^[a-z0-9-]{1,30}$'),
    image        text        NOT NULL,
    environment  text        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('manual', 'branch-head')),
    ref          text        NOT NULL,
    branch       text,
    sha          text,
    state        text        NOT NULL CHECK (state IN ('queued', 'waiting', 'running',
                     'succeeded', 'failed', 'superseded', 'deferred', 'cancelled')),
    requested_by text        NOT NULL,
    source       text        NOT NULL CHECK (source IN ('api', 'push', 'reconcile')),
    not_before   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    started_at   timestamptz,
    finished_at  timestamptz,
    task_name    text,
    attempt      integer     NOT NULL DEFAULT 1 CHECK (attempt >= 1),
    result       jsonb,
    reason       text,
    first_seen_at timestamptz,
    merged_ids   text[]      NOT NULL DEFAULT '{}',
    cancelled_by text,
    task_uid     text,
    rate_limited_attempts integer NOT NULL DEFAULT 0
)`

// Database creates an empty database with fonderie's builds table and
// returns its URL; it is dropped when the test ends.
func Database(t testing.TB) string {
	t.Helper()
	url := storetest.Database(t)
	storetest.Exec(t, url, Schema)
	return url
}

// Insert adds a build to fonderie's table with the columns a test sets
// (the others take their defaults).
func Insert(t testing.TB, url, id, state, createdAt string) {
	t.Helper()
	storetest.Exec(t, url, `INSERT INTO builds (id, image, environment, kind, ref, state, requested_by, source,
		created_at) VALUES ($1, 'agent', 'prod', 'manual', 'main', $2, 'eric', 'api', $3)`, id, state, createdAt)
}
