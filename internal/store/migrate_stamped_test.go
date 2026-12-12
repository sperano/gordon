package store_test

import (
	"testing"
	"testing/fstest"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stampedTable is the version table of the test tracks below.
const stampedTable = "test_migrations"

// stampedFrozen is the test tracks' numbered sequence length.
const stampedFrozen = 1

// emptyDatabase opens a database no migration touched.
func emptyDatabase(t *testing.T) (*store.Store, string) {
	t.Helper()
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, dbURL
}

// versionRows is table's rows, "version name" by version.
func versionRows(t *testing.T, dbURL string) string {
	t.Helper()
	var got string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(string_agg(version || ' ' || coalesce(name, '-'), ', ' ORDER BY version), '')
		FROM `+stampedTable, nil, &got)
	return got
}

// Each migration creates a table, so one applied twice fails.
var (
	frozenA = &fstest.MapFile{Data: []byte("CREATE TABLE a (id int)")}
	earlyY  = &fstest.MapFile{Data: []byte("CREATE TABLE y (id int)")}
	lateZ   = &fstest.MapFile{Data: []byte("CREATE TABLE z (id int)")}
)

// TestMigrateAppliesAStampedMigrationMergedLate: a branch whose
// migration was written before one already applied (merged after it)
// still gets its migration applied, as the next version, and nothing
// already applied runs again; until then the track reads as behind.
func TestMigrateAppliesAStampedMigrationMergedLate(t *testing.T) {
	s, dbURL := emptyDatabase(t)
	first := fstest.MapFS{"m/0001_a.sql": frozenA, "m/202612121530_z.sql": lateZ}
	if n, err := s.MigrateFS(ctx, first, stampedTable, stampedFrozen); n != 2 || err != nil {
		t.Fatalf("first Migrate = %d, %v; want 2, nil", n, err)
	}
	second := fstest.MapFS{"m/0001_a.sql": frozenA, "m/202612120900_y.sql": earlyY, "m/202612121530_z.sql": lateZ}
	if v, err := s.TrackVersionFS(ctx, second, stampedTable, stampedFrozen); v != 2 || err != nil {
		t.Fatalf("version before the late merge = %d, %v; want 2 (two of three applied)", v, err)
	}
	if n, err := s.MigrateFS(ctx, second, stampedTable, stampedFrozen); n != 1 || err != nil {
		t.Fatalf("second Migrate = %d, %v; want 1, nil", n, err)
	}
	if got, want := versionRows(t, dbURL), "1 0001_a.sql, 2 202612121530_z.sql, 3 202612120900_y.sql"; got != want {
		t.Fatalf("version rows = %q, want %q", got, want)
	}
	if v, err := s.TrackVersionFS(ctx, second, stampedTable, stampedFrozen); v != 3 || err != nil {
		t.Fatalf("version after the late merge = %d, %v; want 3", v, err)
	}
	if n, err := s.MigrateFS(ctx, second, stampedTable, stampedFrozen); n != 0 || err != nil {
		t.Fatalf("third Migrate = %d, %v; want 0, nil", n, err)
	}
}

// TestMigrateNamesAnEarlierReleasesRows: a version table an earlier
// release created (no name column, its rows by version alone) gains the
// column, its numbered rows are named and not applied again, and a
// stamped migration takes the next version, so the earlier release's
// max(version) reading still finds the track at or past its own.
func TestMigrateNamesAnEarlierReleasesRows(t *testing.T) {
	s, dbURL := emptyDatabase(t)
	storetest.Exec(t, dbURL, `CREATE TABLE `+stampedTable+` (
		version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`)
	storetest.Exec(t, dbURL, string(frozenA.Data))
	storetest.Exec(t, dbURL, `INSERT INTO `+stampedTable+` (version) VALUES (1)`)
	fsys := fstest.MapFS{"m/0001_a.sql": frozenA, "m/202612121530_z.sql": lateZ}
	if n, err := s.MigrateFS(ctx, fsys, stampedTable, stampedFrozen); n != 1 || err != nil {
		t.Fatalf("Migrate = %d, %v; want 1, nil", n, err)
	}
	if got, want := versionRows(t, dbURL), "1 0001_a.sql, 2 202612121530_z.sql"; got != want {
		t.Fatalf("version rows = %q, want %q", got, want)
	}
	if n, err := s.MigrateFS(ctx, fsys, stampedTable, stampedFrozen); n != 0 || err != nil {
		t.Fatalf("Migrate again = %d, %v; want 0, nil", n, err)
	}
}

// TestTrackVersionReadsAnUnnamedRowAsItsNumberedMigration: a numbered
// row without a name (an earlier release recorded it after the column
// was added) counts as that numbered migration.
func TestTrackVersionReadsAnUnnamedRowAsItsNumberedMigration(t *testing.T) {
	s, dbURL := emptyDatabase(t)
	fsys := fstest.MapFS{"m/0001_a.sql": frozenA, "m/202612121530_z.sql": lateZ}
	if _, err := s.MigrateFS(ctx, fsys, stampedTable, stampedFrozen); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE `+stampedTable+` SET name = NULL WHERE version = 1`)
	if v, err := s.TrackVersionFS(ctx, fsys, stampedTable, stampedFrozen); v != 2 || err != nil {
		t.Fatalf("version = %d, %v; want 2", v, err)
	}
}

// TestTrackVersionReadsAnEarlierReleasesTable: a version table an
// earlier release created (no name column) reads its rows as their
// numbered migrations, so a binary with a migration more reads it as
// behind rather than failing on the missing column.
func TestTrackVersionReadsAnEarlierReleasesTable(t *testing.T) {
	s, dbURL := emptyDatabase(t)
	storetest.Exec(t, dbURL, `CREATE TABLE `+stampedTable+` (
		version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`)
	storetest.Exec(t, dbURL, `INSERT INTO `+stampedTable+` (version) VALUES (1)`)
	fsys := fstest.MapFS{"m/0001_a.sql": frozenA, "m/202612121530_z.sql": lateZ}
	if v, err := s.TrackVersionFS(ctx, fsys, stampedTable, stampedFrozen); v != 1 || err != nil {
		t.Fatalf("version = %d, %v; want 1 (one of two applied)", v, err)
	}
	frozenOnly := fstest.MapFS{"m/0001_a.sql": frozenA}
	if v, err := s.TrackVersionFS(ctx, frozenOnly, stampedTable, stampedFrozen); v != 1 || err != nil {
		t.Fatalf("version with the numbered migration only = %d, %v; want 1", v, err)
	}
}

// TestSchemaVersionsCountsAMissingMigration: a v2 track whose highest
// version is past this binary's but that lacks one of its migrations
// reads as behind (how many of them it has), not as ahead.
func TestSchemaVersionsCountsAMissingMigration(t *testing.T) {
	s, dbURL := storetest.Open(t)
	latest := store.LatestVersions()
	storetest.Exec(t, dbURL, `DELETE FROM schema_migrations_v2 WHERE version = 5`)
	storetest.Exec(t, dbURL, `INSERT INTO schema_migrations_v2 (version, name) VALUES ($1, 'newer.sql')`, latest.V2+1)
	want := store.Versions{V1: latest.V1, V2: latest.V2 - 1}
	if v, err := s.SchemaVersions(ctx); v != want || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, want)
	}
}

// TestMigrateV2Before: the helper stops right before the named v2
// migration and refuses a name the track does not have.
func TestMigrateV2Before(t *testing.T) {
	s, _ := emptyDatabase(t)
	names := store.MigrationNamesV2()
	if err := s.MigrateV2Before(ctx, names[len(names)-1]); err != nil {
		t.Fatal(err)
	}
	latest := store.LatestVersions()
	want := store.Versions{V1: latest.V1, V2: latest.V2 - 1}
	if v, err := s.SchemaVersions(ctx); v != want || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, want)
	}
	if err := s.MigrateV2Before(ctx, "missing.sql"); err == nil || err.Error() != "no v2 migration missing.sql" {
		t.Fatalf("MigrateV2Before(missing.sql) = %v; want no v2 migration missing.sql", err)
	}
}
