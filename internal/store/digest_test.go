package store

import (
	"encoding/hex"
	"testing"
)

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
		// Same concatenation as base[0][0]'s name and SQL, split elsewhere.
		{"bytes moved from name to sql", trs, [][]migration{{{1, "0001_a.sq", "lSELECT 1"}}, base[1]}},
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

func TestMigrationsDigestIsStable32ByteHex(t *testing.T) {
	const digestBytes = 32
	d := MigrationsDigest()
	raw, err := hex.DecodeString(d)
	if err != nil || len(raw) != digestBytes || d != MigrationsDigest() {
		t.Fatalf("MigrationsDigest = %q, want a stable hex encoding of %d bytes", d, digestBytes)
	}
}
