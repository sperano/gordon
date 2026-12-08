package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// MigrationsDigest identifies the embedded migrations of every track: a
// hex SHA-256 of each migration's track, version, name and SQL, in the
// order Migrate applies them. Any added, renamed or edited migration
// changes it; storetest keys its migrated template database by it, so a
// template built from other migrations is never reused.
func MigrationsDigest() string {
	sets := make([][]migration, 0, len(tracks))
	for _, tr := range tracks {
		sets = append(sets, tr.embedded())
	}
	return digestMigrations(tracks, sets)
}

// digestMigrations hashes sets[i], the migrations of trs[i]. Every field
// is length-prefixed, so no two different sets hash the same input.
func digestMigrations(trs []track, sets [][]migration) string {
	h := sha256.New()
	field := func(s string) {
		h.Write([]byte(strconv.Itoa(len(s)) + ":" + s))
	}
	for i, tr := range trs {
		field(tr.name)
		field(strconv.Itoa(len(sets[i])))
		for _, m := range sets[i] {
			field(strconv.Itoa(m.version))
			field(m.name)
			field(m.sql)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
