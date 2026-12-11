package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed migrations/*.sql migrations_v2/*.sql
var migrationFiles embed.FS

// migrationLockKey is the advisory lock every migrator takes, so two pods
// starting at once apply each migration exactly once.
const migrationLockKey int64 = 0x676f72646f6e // "gordon"

// track is one numbered migration sequence with its own version table.
// v1 is the frozen API's schema; v2 holds the /v2/ API's new tables. Both
// live in the one database and schema, so a v2 table refers to the same
// rows (a task, a run) the v1 path reads and writes: a task exists once,
// whichever path touches it.
type track struct {
	name  string
	dir   string
	table string
}

var (
	trackV1 = track{name: "v1", dir: "migrations", table: "schema_migrations"}
	trackV2 = track{name: "v2", dir: "migrations_v2", table: "schema_migrations_v2"}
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

// migration is one numbered schema change, applied in its own
// transaction with its version row.
type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations returns dir's migrations in fsys in order; their
// numbers must run 1, 2, 3, ... without a gap.
func loadMigrations(fsys fs.FS, dir string) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || !strings.HasSuffix(e.Name(), ".sql") {
			return nil, fmt.Errorf("migration %s: name is not NNNN_<name>.sql", e.Name())
		}
		body, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: e.Name(), sql: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("migration %s: expected version %d", m.name, i+1)
		}
	}
	return out, nil
}

// embedded returns tr's embedded migrations.
func (tr track) embedded() []migration {
	ms, err := loadMigrations(migrationFiles, tr.dir)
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
// whole version. A track ahead of this binary (a newer release migrated
// it) is left alone.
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
	return applied, nil
}

// migrateTrack applies the migrations of ms that tr's version table
// lacks, creating the table first.
func migrateTrack(ctx context.Context, conn *pgx.Conn, tr track, ms []migration) (int, error) {
	if _, err := conn.Exec(ctx, createVersions(tr)); err != nil {
		return 0, err
	}
	current, err := version(ctx, conn, tr)
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, m := range ms[min(current, len(ms)):] {
		if err := apply(ctx, conn, tr, m); err != nil {
			return applied, err
		}
		applied++
	}
	return applied, nil
}

func createVersions(tr track) string {
	return "CREATE TABLE IF NOT EXISTS " + tr.table + ` (
    version    integer     PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
)`
}

func apply(ctx context.Context, conn *pgx.Conn, tr track, m migration) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("migration %s/%s: %w", tr.name, m.name, err)
		}
		_, err := tx.Exec(ctx, "INSERT INTO "+tr.table+" (version) VALUES ($1)", m.version)
		return err
	})
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func version(ctx context.Context, q querier, tr track) (int, error) {
	var v int
	err := q.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM "+tr.table).Scan(&v)
	return v, err
}

// ErrUnmigrated is SchemaVersions' error when a track's version table
// does not exist: that track was never migrated. Any other error (a lost
// connection, a deadline, a missing grant) is returned as is.
var ErrUnmigrated = errors.New("schema not migrated")

// undefinedTable is PostgreSQL's SQLSTATE for a relation that does not
// exist.
const undefinedTable = "42P01"

// SchemaVersions are the database's applied schema versions; an error
// wrapping ErrUnmigrated when a track was never migrated.
func (s *Store) SchemaVersions(ctx context.Context) (Versions, error) {
	var vs Versions
	for _, tr := range tracks {
		v, err := version(ctx, s.pool, tr)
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
