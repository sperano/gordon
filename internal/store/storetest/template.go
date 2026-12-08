package storetest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
)

// A template database holds the schema every migration of this build
// creates. Open copies it (CREATE DATABASE ... TEMPLATE) instead of
// migrating each test's database from scratch.
//
// Its name ends in a prefix of store.MigrationsDigest, so a template is
// reused by every test process of the same migrations (go test runs
// packages as concurrent processes, and later runs reuse it too) and
// never by a build whose migrations differ. It is built under another
// name and renamed when complete, so a template of the final name is
// always whole; builds are serialized by an advisory lock, and a build
// database whose builder's session is gone (a killed run) is dropped by
// the next builder. A template refuses connections, so nothing a test
// does can change it, and it holds no roles or grants: roles are
// cluster-wide and each test creates and grants its own.
const (
	// templatePrefix starts a ready template's name; the digest follows.
	templatePrefix = "gordon_template_"
	// buildPrefix starts a template under construction's name, followed
	// by its builder's backend PID, "_" and a random suffix.
	buildPrefix = "gordon_template_build_"
	// digestChars is how much of the migrations digest names a template.
	digestChars = 16
	// templateLockKey is the advisory lock (in the admin URL's database)
	// held while a template is looked up or built.
	templateLockKey int64 = 0x676f72646f6e5f74 // "gordon_t"
	// duplicateDatabase is PostgreSQL's SQLSTATE for a name taken.
	duplicateDatabase = "42P04"
)

// templateName is the template of this build's migrations.
func templateName() string {
	return templatePrefix + store.MigrationsDigest()[:digestChars]
}

// template is a ready template database and how to copy it.
type template struct {
	name string
	// fileCopy copies it file by file rather than through the WAL.
	fileCopy bool
}

// createOptions are the CREATE DATABASE options of a copy of t.
func (t template) createOptions() string {
	opts := " TEMPLATE " + pgx.Identifier{t.name}.Sanitize()
	if t.fileCopy {
		opts += " STRATEGY FILE_COPY"
	}
	return opts
}

// templateResult is a process's one attempt at its template.
type templateResult struct {
	tmpl template
	err  error
}

var (
	templatesMu sync.Mutex
	templates   = map[string]templateResult{} // by admin URL
)

// sharedTemplate returns the server's template of this build's
// migrations, built on the process's first call; a failure is kept too,
// so every later test falls back without retrying.
func sharedTemplate(ctx context.Context, admin string) (template, error) {
	templatesMu.Lock()
	defer templatesMu.Unlock()
	if r, ok := templates[admin]; ok {
		return r.tmpl, r.err
	}
	tmpl, err := ensureTemplate(ctx, admin, templateName())
	templates[admin] = templateResult{tmpl: tmpl, err: err}
	return tmpl, err
}

// ensureTemplate returns the template called name, building it first
// unless it exists.
func ensureTemplate(ctx context.Context, admin, name string) (template, error) {
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return template{}, fmt.Errorf("connect to test server: %w", err)
	}
	// Closing the session releases the lock.
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return template{}, fmt.Errorf("template lock: %w", err)
	}
	if err := dropAbandonedBuilds(ctx, conn); err != nil {
		return template{}, err
	}
	tmpl := template{name: name}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).
		Scan(&exists); err != nil {
		return template{}, fmt.Errorf("look up template: %w", err)
	}
	if !exists {
		if err := buildTemplate(ctx, conn, admin, name); err != nil {
			return template{}, err
		}
	}
	if err := conn.QueryRow(ctx, fileCopyFaster, minFileCopyVersion).Scan(&tmpl.fileCopy); err != nil {
		return template{}, fmt.Errorf("read server settings: %w", err)
	}
	return tmpl, nil
}

// minFileCopyVersion is the first server_version_num with CREATE
// DATABASE ... STRATEGY (15); before it every copy is a file copy.
const minFileCopyVersion = 150000

// fileCopyFaster says whether STRATEGY FILE_COPY copies a small database
// faster than the default WAL_LOG: it checkpoints twice, which costs
// nothing without fsync (scripts/test-postgres.sh) and much with it.
const fileCopyFaster = `SELECT current_setting('server_version_num')::int >= $1
    AND NOT current_setting('fsync')::bool`

// abandonedBuilds lists the build databases whose builder's session is
// gone: builders stay connected until the rename.
const abandonedBuilds = `SELECT d.datname FROM pg_database d
WHERE starts_with(d.datname, $1) AND NOT EXISTS (
    SELECT 1 FROM pg_stat_activity a
    WHERE starts_with(d.datname, $1 || a.pid::text || '_'))`

// dropAbandonedBuilds drops what killed builders left behind.
func dropAbandonedBuilds(ctx context.Context, conn *pgx.Conn) error {
	rows, err := conn.Query(ctx, abandonedBuilds, buildPrefix)
	if err != nil {
		return fmt.Errorf("list abandoned template builds: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list abandoned template builds: %w", err)
	}
	for _, n := range names {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{n}.Sanitize()+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop abandoned template build: %w", err)
		}
	}
	return nil
}

// buildTemplate migrates a new database and renames it name. conn is
// the builder's session: the build is named after its PID, so the build
// counts as abandoned once conn is gone. Losing the rename to another
// builder (one not holding this lock) is success: its template is whole.
func buildTemplate(ctx context.Context, conn *pgx.Conn, admin, name string) (err error) {
	suffix, err := randomHex()
	if err != nil {
		return err
	}
	raw := buildPrefix + strconv.FormatUint(uint64(conn.PgConn().PID()), 10) + "_" + suffix
	build := pgx.Identifier{raw}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+build); err != nil {
		return fmt.Errorf("create template build: %w", err)
	}
	defer func() {
		if err != nil {
			conn.Exec(context.WithoutCancel(ctx), "DROP DATABASE IF EXISTS "+build+" WITH (FORCE)") //nolint:errcheck // best effort; a later builder drops it
		}
	}()
	if err := migrate(ctx, admin, raw); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "ALTER DATABASE "+build+" ALLOW_CONNECTIONS false"); err != nil {
		return fmt.Errorf("close template build: %w", err)
	}
	_, err = conn.Exec(ctx, "ALTER DATABASE "+build+" RENAME TO "+pgx.Identifier{name}.Sanitize())
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == duplicateDatabase {
		_, err = conn.Exec(ctx, "DROP DATABASE "+build+" WITH (FORCE)")
		return err
	}
	if err != nil {
		return fmt.Errorf("rename template build: %w", err)
	}
	return nil
}

// migrate applies every migration to the database db.
func migrate(ctx context.Context, admin, db string) error {
	dbURL, err := withDatabase(admin, db)
	if err != nil {
		return err
	}
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("open template build: %w", err)
	}
	defer s.Close()
	if _, err := s.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate template build: %w", err)
	}
	return nil
}
