package store

import (
	"testing"
	"testing/fstest"
)

func TestLoadMigrationsOrdersByNumber(t *testing.T) {
	fsys := fstest.MapFS{
		"m/0002_b.sql": {Data: []byte("SELECT 2")},
		"m/0001_a.sql": {Data: []byte("SELECT 1")},
	}
	ms, err := loadMigrations(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	want := []migration{{1, "0001_a.sql", "SELECT 1"}, {2, "0002_b.sql", "SELECT 2"}}
	if len(ms) != len(want) || ms[0] != want[0] || ms[1] != want[1] {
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
		{"no number", fstest.MapFS{"m/init.sql": {}}, "migration init.sql: name is not NNNN_<name>.sql"},
		{"not sql", fstest.MapFS{"m/0001_a.txt": {}}, "migration 0001_a.txt: name is not NNNN_<name>.sql"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if ms, err := loadMigrations(tc.fsys, "m"); err == nil || err.Error() != tc.want {
				t.Fatalf("loadMigrations = %+v, %v; want %q", ms, err, tc.want)
			}
		})
	}
}

// TestEmbeddedTracks: both tracks' embedded sets load, and LatestVersions
// counts each one's migrations on its own.
func TestEmbeddedTracks(t *testing.T) {
	for _, tr := range tracks {
		ms, err := loadMigrations(migrationFiles, tr.dir)
		if err != nil || len(ms) == 0 {
			t.Fatalf("track %s: %d migrations, %v", tr.name, len(ms), err)
		}
	}
	v1, _ := loadMigrations(migrationFiles, trackV1.dir)
	v2, _ := loadMigrations(migrationFiles, trackV2.dir)
	if got, want := LatestVersions(), (Versions{V1: len(v1), V2: len(v2)}); got != want {
		t.Fatalf("LatestVersions = %+v, want %+v", got, want)
	}
}
