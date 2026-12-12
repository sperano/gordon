package store

import (
	"slices"
	"testing"
	"testing/fstest"
)

// testFrozen is the frozen sequence's length in the loader tests' sets.
const testFrozen = 3

func TestLoadMigrationsOrdersByNumber(t *testing.T) {
	fsys := fstest.MapFS{
		"m/0002_b.sql": {Data: []byte("SELECT 2")},
		"m/0001_a.sql": {Data: []byte("SELECT 1")},
	}
	ms, err := loadMigrations(fsys, "m", testFrozen)
	if err != nil {
		t.Fatal(err)
	}
	want := []migration{{1, "0001_a.sql", "SELECT 1"}, {2, "0002_b.sql", "SELECT 2"}}
	if !slices.Equal(ms, want) {
		t.Fatalf("loadMigrations = %+v, want %+v", ms, want)
	}
}

// TestLoadMigrationsOrdersStampedAfterFrozen: the stamped migrations
// follow the frozen sequence, by key, whatever their names sort as.
func TestLoadMigrationsOrdersStampedAfterFrozen(t *testing.T) {
	fsys := fstest.MapFS{
		"m/202612121530_z.sql": {Data: []byte("SELECT 4")},
		"m/202612120900_y.sql": {Data: []byte("SELECT 3")},
		"m/0002_b.sql":         {Data: []byte("SELECT 2")},
		"m/0001_a.sql":         {Data: []byte("SELECT 1")},
	}
	ms, err := loadMigrations(fsys, "m", testFrozen)
	if err != nil {
		t.Fatal(err)
	}
	want := []migration{
		{1, "0001_a.sql", "SELECT 1"}, {2, "0002_b.sql", "SELECT 2"},
		{202612120900, "202612120900_y.sql", "SELECT 3"}, {202612121530, "202612121530_z.sql", "SELECT 4"},
	}
	if !slices.Equal(ms, want) {
		t.Fatalf("loadMigrations = %+v, want %+v", ms, want)
	}
}

func TestLoadMigrationsRefusesBadSets(t *testing.T) {
	cases := []struct {
		name string
		fsys fstest.MapFS
		want string
	}{
		{"gap", fstest.MapFS{"m/0001_a.sql": {}, "m/0003_c.sql": {}}, "migration 0003_c.sql: expected version 2"},
		{"not from one", fstest.MapFS{"m/0002_b.sql": {}}, "migration 0002_b.sql: expected version 1"},
		{"number past the frozen run", fstest.MapFS{"m/0001_a.sql": {}, "m/0002_b.sql": {}, "m/0003_c.sql": {}, "m/0004_d.sql": {}},
			"migration 0004_d.sql: the numbered migrations end at 0003; name a new one YYYYMMDDHHMM_<name>.sql (date -u +%Y%m%d%H%M)"},
		{"same key twice", fstest.MapFS{"m/202612121530_a.sql": {}, "m/202612121530_b.sql": {}},
			"migration 202612121530_b.sql: key 202612121530 also names 202612121530_a.sql"},
		{"key not a time", fstest.MapFS{"m/202613011200_a.sql": {}}, "migration 202613011200_a.sql: 202613011200 is not a YYYYMMDDHHMM time"},
		{"other width", fstest.MapFS{"m/00001_a.sql": {}}, "migration 00001_a.sql: name is not YYYYMMDDHHMM_<name>.sql"},
		{"no number", fstest.MapFS{"m/init.sql": {}}, "migration init.sql: name is not YYYYMMDDHHMM_<name>.sql"},
		{"not sql", fstest.MapFS{"m/0001_a.txt": {}}, "migration 0001_a.txt: name is not YYYYMMDDHHMM_<name>.sql"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if ms, err := loadMigrations(tc.fsys, "m", testFrozen); err == nil || err.Error() != tc.want {
				t.Fatalf("loadMigrations = %+v, %v; want %q", ms, err, tc.want)
			}
		})
	}
}

// TestEmbeddedTracks: both tracks' embedded sets load, each holds its
// whole frozen sequence, and LatestVersions counts each one's migrations
// on its own.
func TestEmbeddedTracks(t *testing.T) {
	for _, tr := range tracks {
		ms, err := loadMigrations(migrationFiles, tr.dir, tr.frozen)
		if err != nil || len(ms) < tr.frozen || ms[tr.frozen-1].version != tr.frozen {
			t.Fatalf("track %s: %d migrations, %v; want its %d numbered ones first", tr.name, len(ms), err, tr.frozen)
		}
	}
	v1, _ := loadMigrations(migrationFiles, trackV1.dir, trackV1.frozen)
	v2, _ := loadMigrations(migrationFiles, trackV2.dir, trackV2.frozen)
	if got, want := LatestVersions(), (Versions{V1: len(v1), V2: len(v2)}); got != want {
		t.Fatalf("LatestVersions = %+v, want %+v", got, want)
	}
}
