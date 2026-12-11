package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// pullRequestMergesV2Version is v2 0038_pull_request_merges, the last
// migration before a project color could be RGB.
const pullRequestMergesV2Version = 38

// namedProjectColors are the named colors 0034's check allowed, which
// 0039's check must keep.
var namedProjectColors = []string{"violet", "teal", "orange", "pink", "blue", "green"}

const insertProjectColor = `INSERT INTO project_settings (project, color, default_agent, default_mode, concurrency_slots)
	VALUES ($1, $2, 'claude-opus', 'do', 1)`

// TestMigrateProjectColorRGB: 0039 keeps every named color already stored,
// still accepts each one on a new row, and lets a row take a lowercase
// #rrggbb, which 0034's check refused, while its check still refuses any
// other color.
func TestMigrateProjectColorRGB(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, pullRequestMergesV2Version); err != nil {
		t.Fatal(err)
	}
	for _, color := range namedProjectColors {
		storetest.Exec(t, dbURL, insertProjectColor, "stored-"+color, color)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, color := range namedProjectColors {
		if err := execErr(dbURL, insertProjectColor, "new-"+color, color); err != nil {
			t.Errorf("named color %q after 0039 = %v, want accepted", color, err)
		}
	}
	storetest.Exec(t, dbURL, insertProjectColor, "rgb", "#1a2b3c")
	for _, color := range []string{"red", "#ABCDEF", "#abc", "#abcdeg", "#abcdef0", "abcdef"} {
		err := execErr(dbURL, insertProjectColor, "bad", color)
		if !violatesCheck(err) {
			t.Errorf("color %q after 0039 = %v, want a check violation", color, err)
		}
	}
	for _, color := range namedProjectColors {
		checkProjectColor(t, dbURL, "stored-"+color, color)
		checkProjectColor(t, dbURL, "new-"+color, color)
	}
	checkProjectColor(t, dbURL, "rgb", "#1a2b3c")
}

func checkProjectColor(t *testing.T, dbURL, project, want string) {
	t.Helper()
	var color string
	storetest.QueryRow(t, dbURL, `SELECT color FROM project_settings WHERE project = $1`, []any{project}, &color)
	if color != want {
		t.Errorf("%s color after 0039 = %q, want %q", project, color, want)
	}
}
