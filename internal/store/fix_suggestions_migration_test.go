package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// apiTokensV2Version is v2 0016_api_tokens, the last migration before
// the fix-suggestions flag.
const apiTokensV2Version = 16

// TestMigrateFixSuggestionsAfterAPITokens: a database migrated through v2
// 0016_api_tokens (the last one before the fix-suggestions flag) applies
// 0017_fix_suggestions on top,
// turning the flag on for the rows it already held (the backfill) and
// leaving the sibling pull request rows alone.
func TestMigrateFixSuggestionsAfterAPITokens(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, apiTokensV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES (42, 'gordon', 'T', 'review', 'do')`)
	storetest.Exec(t, dbURL, `INSERT INTO pull_request_files (repository, number, vikunja_id, files)
		VALUES ('sperano/gordon', 7, 42, '{a.go}')`)
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-apiTokensV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after 0016", n, err, latest.V2-apiTokensV2Version)
	}
	if v, err := s.SchemaVersions(ctx); v != latest || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, latest)
	}
	var project, task bool
	storetest.QueryRow(t, dbURL, `SELECT fix_suggestions FROM project_settings WHERE project = 'gordon'`, nil, &project)
	storetest.QueryRow(t, dbURL, `SELECT flag_fix_suggestions FROM tasks WHERE vikunja_id = 42`, nil, &task)
	if !project || !task {
		t.Fatalf("after 0017: project fix_suggestions = %t, task flag_fix_suggestions = %t; want both on", project, task)
	}
	var files string
	storetest.QueryRow(t, dbURL, `SELECT array_to_string(files, ',') FROM pull_request_files WHERE number = 7`, nil, &files)
	if files != "a.go" {
		t.Fatalf("pull_request_files row after 0017 = %q, want a.go", files)
	}
}
