package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// retiredQueuedNoticeMigration is the v1 migration that finishes the
// queued notices of held runs still unfinished.
const retiredQueuedNoticeMigration = "202612212319_retired_queued_notice.sql"

// TestRetiredQueuedNoticeMigration: an unfinished queued notice on a task
// is finished as done, its lease released, whatever its state; a
// finished one, another notice kind and a queued notice on another
// target keep what they recorded.
func TestRetiredQueuedNoticeMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateBefore(ctx, retiredQueuedNoticeMigration); err != nil {
		t.Fatal(err)
	}
	inbox := seedOldInbox(t, dbURL, "task/updated/7/done", "task/updated", "done")
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, value, family, state, last_error,
			lease_token, lease_owner, lease_until) VALUES
		($1, 'pending', 'post-notice', 'task/7', 'queued', 'task-queued', 'pending', 'try again', NULL, NULL, NULL),
		($1, 'running', 'post-notice', 'task/7', 'queued', 'task-queued', 'running', '',
			gen_random_uuid(), 'old-worker', now() + interval '1 minute'),
		($1, 'ambiguous', 'post-notice', 'task/7', 'queued', 'task-queued', 'ambiguous', 'timeout', NULL, NULL, NULL),
		($1, 'dead', 'post-notice', 'task/7', 'queued', 'task-queued', 'failed', 'gone', NULL, NULL, NULL),
		($1, 'failed-notice', 'post-notice', 'task/7', 'failed', 'task-implement', 'pending', '', NULL, NULL, NULL),
		($1, 'github-queued', 'post-notice', 'github/sperano/gordon/pr/3', 'queued', 'pr-followup',
			'running', '', gen_random_uuid(), 'old-worker', now() + interval '1 minute')`,
		inbox)

	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"pending":       "done||false|true",
		"running":       "done||false|true",
		"ambiguous":     "done||false|true",
		"dead":          "failed|gone|false|false",
		"failed-notice": "pending||false|false",
		// The clause is limited to task targets: another target's keeps
		// its state and its lease.
		"github-queued": "running||true|false",
	}
	got := retiredActionStates(t, dbURL)
	for key, w := range want {
		if got[key] != w {
			t.Errorf("action %s state|last_error|leased|finished = %q, want %q", key, got[key], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("actions %v, want %d", got, len(want))
	}
}
