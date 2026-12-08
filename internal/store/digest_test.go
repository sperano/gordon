package store

import "testing"

func TestDigestMigrationsChangesWithEveryField(t *testing.T) {
	trs := []track{trackV1, trackV2}
	base := [][]migration{{{1, "0001_a.sql", "SELECT 1"}}, {{1, "0001_b.sql", "SELECT 2"}}}
	cases := []struct {
		name string
		trs  []track
		sets [][]migration
	}{
		{"edited sql", trs, [][]migration{{{1, "0001_a.sql", "SELECT 3"}}, base[1]}},
		{"renamed", trs, [][]migration{{{1, "0001_c.sql", "SELECT 1"}}, base[1]}},
		{"added", trs, [][]migration{base[0], {{1, "0001_b.sql", "SELECT 2"}, {2, "0002_c.sql", ""}}}},
		{"moved to the other track", trs, [][]migration{{}, {base[0][0], base[1][0]}}},
		{"tracks swapped", []track{trackV2, trackV1}, base},
		{"sql split across files", trs, [][]migration{{{1, "0001_a.sql", "SELECT 1SELECT 2"}}, {{1, "0001_b.sql", ""}}}},
	}
	want := digestMigrations(trs, base)
	if again := digestMigrations(trs, base); again != want {
		t.Fatalf("digest not deterministic: %s then %s", want, again)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := digestMigrations(tc.trs, tc.sets); got == want {
				t.Fatalf("digest unchanged: %s", got)
			}
		})
	}
}

func TestMigrationsDigestIsHexSHA256(t *testing.T) {
	const sha256HexLen = 64
	d := MigrationsDigest()
	if len(d) != sha256HexLen || d != MigrationsDigest() {
		t.Fatalf("MigrationsDigest = %q, want a stable %d-character hex digest", d, sha256HexLen)
	}
}
