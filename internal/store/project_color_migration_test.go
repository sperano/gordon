package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// buildStreamsIndexV2Version is v2 0033_build_streams_index, the last
// migration before the project colors: the version a deployment that
// ran the build streams has.
const buildStreamsIndexV2Version = 33

// TestMigrateProjectColorAfterBuildStreams: a database at 0033 applies
// 0034_project_color (and what follows) on top, its existing projects
// left uncolored.
func TestMigrateProjectColorAfterBuildStreams(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, buildStreamsIndexV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var uncolored bool
	storetest.QueryRow(t, dbURL, `SELECT color IS NULL FROM project_settings WHERE project = 'gordon'`, nil, &uncolored)
	if !uncolored {
		t.Fatal("an existing project got a color, want none")
	}
}
