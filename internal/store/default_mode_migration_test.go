package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// pullRequestMergesV2Version is v2 0038_pull_request_merges, the last
// migration before ask became the default mode.
const pullRequestMergesV2Version = 38

// TestMigrateDefaultModeAsk: 0039 moves a row still at its do seed to ask
// and leaves an edited do, and every other mode, as they were.
func TestMigrateDefaultModeAsk(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, pullRequestMergesV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots, updated_by)
		VALUES ('seeded', 'claude-opus', 'do', 1, NULL), ('edited', 'claude-opus', 'do', 1, 'eric'),
		       ('discuss', 'claude-opus', 'discuss', 1, NULL)`)
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-pullRequestMergesV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0038", n, err, latest.V2-pullRequestMergesV2Version)
	}
	for _, c := range []struct{ project, want string }{
		{"seeded", "ask"}, {"edited", "do"}, {"discuss", "discuss"},
	} {
		var mode string
		storetest.QueryRow(t, dbURL, `SELECT default_mode FROM project_settings WHERE project = $1`,
			[]any{c.project}, &mode)
		if mode != c.want {
			t.Errorf("%s default_mode after 0039 = %q, want %q", c.project, mode, c.want)
		}
	}
}
