package store

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed migrations/*.sql migrations_v2/*.sql
var migrationFiles embed.FS

// migrationLockKey is the advisory lock every migrator takes, so two pods
// starting at once apply each migration exactly once.
const migrationLockKey int64 = 0x676f72646f6e // "gordon"

// track is one migration sequence with its own version table. v1 is the
// frozen API's schema; v2 holds the /v2/ API's new tables. Both live in
// the one database and schema, so a v2 table refers to the same rows (a
// task, a run) the v1 path reads and writes: a task exists once,
// whichever path touches it.
//
// A track's first frozen migrations are numbered 1, 2, 3, ... without a
// gap; every later one is keyed by the UTC minute it was written
// (YYYYMMDDHHMM), so branches written at the same time never take the
// same name. The version table records each applied migration by file
// name, and its version column stays a sequence: a stamped migration
// takes the next one when it is applied.
type track struct {
	name   string
	dir    string
	table  string
	frozen int
}

// Frozen migration counts: the numbered sequence each track had when
// new migrations moved to timestamp keys. Never raise them.
const (
	frozenV1 = 10
	frozenV2 = 48
)

var (
	trackV1 = track{name: "v1", dir: "migrations", table: "schema_migrations", frozen: frozenV1}
	trackV2 = track{name: "v2", dir: "migrations_v2", table: "schema_migrations_v2", frozen: frozenV2}
	// tracks are applied in this order: a v2 migration may refer to every
	// v1 table.
	tracks = []track{trackV1, trackV2}
)

// Versions are schema versions, one per migration track.
type Versions struct {
	V1 int `json:"v1"`
	V2 int `json:"v2"`
}

// set records v as tr's version.
func (vs *Versions) set(tr track, v int) {
	if tr == trackV2 {
		vs.V2 = v
		return
	}
	vs.V1 = v
}

// migration is one schema change, applied in its own transaction with
// its version row. version is the number its file name starts with: its
// place in the frozen sequence, or its YYYYMMDDHHMM key.
type migration struct {
	version int
	name    string
	sql     string
}

// stamped reports whether m comes after tr's frozen sequence.
func (tr track) stamped(m migration) bool {
	return m.version > tr.frozen
}

// embedded returns tr's embedded migrations.
func (tr track) embedded() []migration {
	ms, err := loadMigrations(migrationFiles, tr.dir, tr.frozen)
	if err != nil {
		panic(err) // the embedded set is fixed at build time and tested
	}
	return ms
}

// LatestVersions are the schema versions this binary's migrations reach.
func LatestVersions() Versions {
	var vs Versions
	for _, tr := range tracks {
		vs.set(tr, len(tr.embedded()))
	}
	return vs
}

// Migrate applies the migrations the database lacks, v1's then v2's, and
// returns how many it applied. It holds an advisory lock for the whole
// run, so concurrent migrators serialize; each migration commits with its
// version row, so a migrator killed midway leaves each track at its last
// whole version. A migration a newer release applied that this binary
// does not have is left alone. Last, still under the lock, it adds the
// search index when it can (ensureSearchIndex).
func (s *Store) Migrate(ctx context.Context) (int, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return 0, fmt.Errorf("migration lock: %w", err)
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLockKey) //nolint:errcheck // released with the session anyway
	applied := 0
	for _, tr := range tracks {
		n, err := migrateTrack(ctx, conn.Conn(), tr, tr.embedded())
		applied += n
		if err != nil {
			return applied, err
		}
	}
	return applied, ensureSearchIndex(ctx, conn.Conn())
}

// migrateTrack applies, in order, the migrations of ms that tr's version
// table does not name, preparing the table first.
func migrateTrack(ctx context.Context, conn *pgx.Conn, tr track, ms []migration) (int, error) {
	if err := prepareVersions(ctx, conn, tr, ms); err != nil {
		return 0, err
	}
	done, err := readApplied(ctx, conn, tr, ms)
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, m := range ms {
		if done.names[m.name] {
			continue
		}
		if err := apply(ctx, conn, tr, m); err != nil {
			return applied, err
		}
		applied++
	}
	return applied, nil
}

// prepareVersions creates tr's version table, adds its name column to a
// table an earlier release created, and names the frozen migrations'
// rows an earlier release recorded by version alone.
func prepareVersions(ctx context.Context, conn *pgx.Conn, tr track, ms []migration) error {
	if _, err := conn.Exec(ctx, createVersions(tr)); err != nil {
		return err
	}
	var named bool
	err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_attribute
WHERE attrelid = $1::regclass AND attname = 'name' AND NOT attisdropped)`, tr.table).Scan(&named)
	if err != nil {
		return err
	}
	if !named {
		// Only when missing: the ALTER locks out every reader of the table.
		if _, err := conn.Exec(ctx, "ALTER TABLE "+tr.table+" ADD COLUMN IF NOT EXISTS name text UNIQUE"); err != nil {
			return err
		}
	}
	var versions []int32
	var names []string
	for _, m := range ms {
		if !tr.stamped(m) {
			versions, names = append(versions, int32(m.version)), append(names, m.name)
		}
	}
	_, err = conn.Exec(ctx, "UPDATE "+tr.table+` t SET name = f.name
FROM unnest($1::integer[], $2::text[]) AS f(version, name)
WHERE t.version = f.version AND t.name IS NULL`, versions, names)
	return err
}

func createVersions(tr track) string {
	return "CREATE TABLE IF NOT EXISTS " + tr.table + ` (
    version    integer     PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now(),
    name       text        UNIQUE
)`
}

// apply runs m and records it: a frozen migration under its own number,
// a stamped one under the next version of the sequence.
func apply(ctx context.Context, conn *pgx.Conn, tr track, m migration) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("migration %s/%s: %w", tr.name, m.name, err)
		}
		var err error
		if tr.stamped(m) {
			_, err = tx.Exec(ctx, "INSERT INTO "+tr.table+" (version, name) SELECT coalesce(max(version), 0) + 1, $1 FROM "+tr.table, m.name)
		} else {
			_, err = tx.Exec(ctx, "INSERT INTO "+tr.table+" (version, name) VALUES ($1, $2)", m.version, m.name)
		}
		return err
	})
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// applied is what tr's version table holds: the highest version and
// the migrations it names.
type applied struct {
	max   int
	names map[string]bool
}

// undefinedColumn is PostgreSQL's SQLSTATE for a column that does not
// exist.
const undefinedColumn = "42703"

// readApplied reads tr's version table; a row an earlier release
// recorded without a name, or in a table it created without the name
// column (one the migrator has not upgraded yet), is named after the
// frozen migration of its version in ms.
func readApplied(ctx context.Context, q querier, tr track, ms []migration) (applied, error) {
	frozen := make(map[int]string, tr.frozen)
	for _, m := range ms {
		if !tr.stamped(m) {
			frozen[m.version] = m.name
		}
	}
	a, err := readVersionRows(ctx, q, "SELECT version, coalesce(name, '') FROM "+tr.table, frozen)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedColumn {
		return readVersionRows(ctx, q, "SELECT version, '' FROM "+tr.table, frozen)
	}
	return a, err
}

// readVersionRows runs query, which selects a version table's version
// and name, naming an unnamed row from frozen.
func readVersionRows(ctx context.Context, q querier, query string, frozen map[int]string) (applied, error) {
	rows, err := q.Query(ctx, query)
	if err != nil {
		return applied{}, err
	}
	a := applied{names: make(map[string]bool)}
	var version int
	var name string
	_, err = pgx.ForEachRow(rows, []any{&version, &name}, func() error {
		a.max = max(a.max, version)
		if name == "" {
			name = frozen[version]
		}
		a.names[name] = true
		return nil
	})
	return a, err
}

// trackVersion is tr's schema version for a binary embedding ms: the
// highest applied version when every migration of ms is applied, how
// many of them are otherwise. It is below len(ms) exactly when one is
// missing, and above it when a newer release applied more.
func trackVersion(ctx context.Context, q querier, tr track, ms []migration) (int, error) {
	a, err := readApplied(ctx, q, tr, ms)
	if err != nil {
		return 0, err
	}
	have := 0
	for _, m := range ms {
		if a.names[m.name] {
			have++
		}
	}
	if have < len(ms) {
		return have, nil
	}
	return a.max, nil
}

// ErrUnmigrated is SchemaVersions' error when a track's version table
// does not exist: that track was never migrated. Any other error (a lost
// connection, a deadline, a missing grant) is returned as is.
var ErrUnmigrated = errors.New("schema not migrated")

// undefinedTable is PostgreSQL's SQLSTATE for a relation that does not
// exist.
const undefinedTable = "42P01"

// SchemaVersions are the database's schema versions (trackVersion: below
// LatestVersions exactly when a migration of this binary is missing); an
// error wrapping ErrUnmigrated when a track was never migrated.
func (s *Store) SchemaVersions(ctx context.Context) (Versions, error) {
	var vs Versions
	for _, tr := range tracks {
		v, err := trackVersion(ctx, s.pool, tr, tr.embedded())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
			return Versions{}, fmt.Errorf("schema %s: %w: %w", tr.name, ErrUnmigrated, err)
		}
		if err != nil {
			return Versions{}, fmt.Errorf("schema %s: %w", tr.name, err)
		}
		vs.set(tr, v)
	}
	return vs, nil
}
