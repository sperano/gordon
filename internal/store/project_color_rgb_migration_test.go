package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// defaultModeAskV2Version is v2 0039_default_mode_ask, the last
// migration before a project color could be RGB.
const defaultModeAskV2Version = 39

// TestMigrateProjectColorRGB: 0040 keeps the named colors already stored
// and lets a row take a lowercase #rrggbb, which 0034's check refused,
// while its check still refuses any other color.
func TestMigrateProjectColorRGB(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, defaultModeAskV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, color, default_agent, default_mode, concurrency_slots)
		VALUES ('named', 'teal', 'claude-opus', 'do', 1)`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, color, default_agent, default_mode, concurrency_slots)
		VALUES ('rgb', '#1a2b3c', 'claude-opus', 'do', 1)`)
	for _, color := range []string{"red", "#ABCDEF", "#abc", "#abcdeg", "#abcdef0", "abcdef"} {
		err := execErr(dbURL, `INSERT INTO project_settings (project, color, default_agent, default_mode, concurrency_slots)
			VALUES ('bad', $1, 'claude-opus', 'do', 1)`, color)
		if !violatesCheck(err) {
			t.Errorf("color %q after 0040 = %v, want a check violation", color, err)
		}
	}
	for _, c := range []struct{ project, want string }{{"named", "teal"}, {"rgb", "#1a2b3c"}} {
		var color string
		storetest.QueryRow(t, dbURL, `SELECT color FROM project_settings WHERE project = $1`, []any{c.project}, &color)
		if color != c.want {
			t.Errorf("%s color after 0040 = %q, want %q", c.project, color, c.want)
		}
	}
}
