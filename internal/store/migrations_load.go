package store

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// frozenDigits is the width of a frozen migration's number (0001).
	frozenDigits = 4
	// stampLayout is a later migration's key: the UTC minute it was
	// written, `date -u +%Y%m%d%H%M`.
	stampLayout = "200601021504"
)

// loadMigrations returns dir's migrations in fsys in order: the frozen
// ones, numbered 1, 2, 3, ... up to at most frozen without a gap, then
// the stamped ones by key, which must be unique.
func loadMigrations(fsys fs.FS, dir string, frozen int) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		v, err := migrationKey(e.Name(), frozen)
		if err != nil {
			return nil, err
		}
		body, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: e.Name(), sql: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		switch {
		case m.version <= frozen && m.version != i+1:
			return nil, fmt.Errorf("migration %s: expected version %d", m.name, i+1)
		case i > 0 && m.version == out[i-1].version:
			return nil, fmt.Errorf("migration %s: key %d also names %s", m.name, m.version, out[i-1].name)
		}
	}
	return out, nil
}

// migrationKey is the number a migration's file name starts with: a
// frozen number up to frozen, or a YYYYMMDDHHMM key.
func migrationKey(name string, frozen int) (int, error) {
	num, _, ok := strings.Cut(name, "_")
	v, err := strconv.Atoi(num)
	if !ok || err != nil || !strings.HasSuffix(name, ".sql") {
		return 0, fmt.Errorf("migration %s: name is not YYYYMMDDHHMM_<name>.sql", name)
	}
	switch len(num) {
	case frozenDigits:
		if v > frozen {
			return 0, fmt.Errorf("migration %s: the numbered migrations end at %04d; name a new one YYYYMMDDHHMM_<name>.sql (date -u +%%Y%%m%%d%%H%%M)", name, frozen)
		}
		return v, nil
	case len(stampLayout):
		if _, err := time.Parse(stampLayout, num); err != nil {
			return 0, fmt.Errorf("migration %s: %s is not a YYYYMMDDHHMM time", name, num)
		}
		return v, nil
	}
	return 0, fmt.Errorf("migration %s: name is not YYYYMMDDHHMM_<name>.sql", name)
}
