package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// searchTextMigration adds tasks.search_text.
const searchTextMigration = "202612220138_task_search_text.sql"

// TestMigrateIndexesSearch: a role that may create pg_trgm (the test
// server's superuser) gets the extension and the search index, which
// SearchTasks' word conditions use.
func TestMigrateIndexesSearch(t *testing.T) {
	s, dbURL := storetest.Open(t)
	indexed, err := s.SearchIndexed(ctx)
	if err != nil || !indexed {
		t.Fatalf("SearchIndexed = %v, %v; want true", indexed, err)
	}
	cond, args := store.WordConditions([]string{"Box"}, 1)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// The table is too small for the planner to choose the index unless
	// a sequential scan is ruled out.
	if _, err := conn.Exec(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, "EXPLAIN SELECT t.id FROM tasks t WHERE "+cond, args...)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), store.SearchIndex) {
		t.Fatalf("plan of %s:\n%s\nwant it to use %s", cond, strings.Join(plan, "\n"), store.SearchIndex)
	}
}

// TestMigrateLeavesSearchUnindexedWithoutTheExtension: a schema owner
// that may not create pg_trgm (no CREATE on the database, as deployed)
// migrates, and search answers unindexed; once the database's owner
// installs the extension, the next migrate run adds the index.
func TestMigrateLeavesSearchUnindexedWithoutTheExtension(t *testing.T) {
	dbURL := storetest.Database(t)
	name := role(t, dbURL)
	storetest.Exec(t, dbURL, "GRANT USAGE, CREATE ON SCHEMA public TO "+name)
	s, err := store.Open(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate without CREATE on the database = %v, want nil", err)
	}
	if indexed, err := s.SearchIndexed(ctx); err != nil || indexed {
		t.Fatalf("SearchIndexed = %v, %v; want false", indexed, err)
	}
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, description, description_format)
		VALUES ('gordon', 'Board', 'do', 'backlog', '<p>a 50% cut</p>', 'html') RETURNING id`, nil, &id)
	views, err := s.SearchTasks(ctx, store.TaskSearch{Words: []string{"50%"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{id}; !reflect.DeepEqual(got, want) {
		t.Fatalf("unindexed SearchTasks(50%%) = %v, want %v", got, want)
	}
	storetest.Exec(t, dbURL, "CREATE EXTENSION pg_trgm")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.SearchIndexed(ctx); err != nil || !indexed {
		t.Fatalf("SearchIndexed after the extension = %v, %v; want true", indexed, err)
	}
}

// TestSearchTextMigrationFillsExistingTasks: the migration computes the
// text of the tasks already stored.
func TestSearchTextMigrationFillsExistingTasks(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, searchTextMigration); err != nil {
		t.Fatal(err)
	}
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, description, description_format)
		VALUES ('gordon', 'Old TITLE', 'do', 'backlog', '<p>R&amp;D</p>', 'html') RETURNING id`, nil, &id)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var text string
	storetest.QueryRow(t, dbURL, `SELECT search_text FROM tasks WHERE id = $1`, []any{id}, &text)
	if want := "old title  r&d "; text != want {
		t.Fatalf("search_text = %q, want %q", text, want)
	}
}

// TestExtensionRefused: a CREATE EXTENSION the role may not run (42501)
// or the server lacks the files of (58P01), wrapped or not, is tolerated;
// any other failure fails migrate.
func TestExtensionRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"insufficient privilege", &pgconn.PgError{Code: "42501"}, true},
		{"undefined file", &pgconn.PgError{Code: "58P01"}, true},
		{"wrapped undefined file", fmt.Errorf("exec: %w", &pgconn.PgError{Code: "58P01"}), true},
		{"connection failure", &pgconn.PgError{Code: "08006"}, false},
		{"not a server error", errors.New("conn closed"), false},
	} {
		if got := store.ExtensionRefused(tc.err); got != tc.want {
			t.Errorf("ExtensionRefused(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestMigrateFailsWhileTasksIsLocked: with the search index missing and
// tasks locked by another transaction, building it gives up at the lock
// timeout (55P03) and fails migrate; the next run, once the lock is
// gone, builds it.
func TestMigrateFailsWhileTasksIsLocked(t *testing.T) {
	s, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, "DROP INDEX "+store.SearchIndex)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "LOCK TABLE tasks IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Migrate(ctx)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable ||
		!strings.Contains(err.Error(), "create index "+store.SearchIndex+": ") {
		t.Fatalf("Migrate while tasks is locked = %v, want create index %s failing with 55P03", err, store.SearchIndex)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.SearchIndexed(ctx); err != nil || !indexed {
		t.Fatalf("SearchIndexed after the lock = %v, %v; want true", indexed, err)
	}
}
