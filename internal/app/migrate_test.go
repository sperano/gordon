package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/store/storetest"
)

// searchUnindexed is the warning of a migrate run that could not index
// the task search.
const searchUnindexed = `"level":"WARN","msg":"task search unindexed: the database lacks the pg_trgm extension, which the schema owner may not create","index":"tasks_search_trgm"`

// TestMigrateWarnsOfAnUnindexedSearch: a schema owner without CREATE on
// the database (as deployed) migrates, and the run warns that the
// search is unindexed.
func TestMigrateWarnsOfAnUnindexedSearch(t *testing.T) {
	dbURL := storetest.Database(t)
	owner := "gordon_owner_" + storetest.Random(t)
	storetest.Exec(t, dbURL, "CREATE ROLE "+owner+" LOGIN PASSWORD '"+rolePassword+"'")
	t.Cleanup(func() {
		storetest.Exec(t, dbURL, "DROP OWNED BY "+owner)
		storetest.Exec(t, storetest.AdminURL(t), "DROP ROLE IF EXISTS "+owner)
	})
	storetest.Exec(t, dbURL, "GRANT USAGE, CREATE ON SCHEMA public TO "+owner)
	var logs bytes.Buffer
	cfg := config.Migrate{Common: config.Common{DatabaseURL: storetest.WithUser(t, dbURL, owner, rolePassword)}}
	if err := Migrate(context.Background(), cfg, logging.New(&logs, slog.LevelInfo)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if !strings.Contains(logs.String(), searchUnindexed) {
		t.Fatalf("migrate log %s, want %s", logs.String(), searchUnindexed)
	}
}
