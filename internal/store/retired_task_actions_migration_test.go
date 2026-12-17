package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// retiredTaskActionsMigration is the v1 migration that finishes the
// queued actions of the kinds that only wrote a Vikunja card.
const retiredTaskActionsMigration = "202612170825_retired_task_actions.sql"

// TestRetiredTaskActionsMigration: an unfinished bucket move, status
// projection, reaction on a task comment or unanswered notice on a task
// is finished as done, its lease released, whatever its state; a
// finished one, a GitHub reaction, another notice kind and an
// unanswered notice on another target keep what they recorded.
func TestRetiredTaskActionsMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateBefore(ctx, retiredTaskActionsMigration); err != nil {
		t.Fatal(err)
	}
	inbox := seedOldInbox(t, dbURL, "task/updated/7/done", "task/updated", "done")
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, value, family, state, last_error,
			lease_token, lease_owner, lease_until) VALUES
		($1, 'bucket', 'move-bucket', 'task/7', 'Doing', 'task-implement', 'pending', 'try again', NULL, NULL, NULL),
		($1, 'projection', 'project-status', 'task/7', 'running', 'task-projection', 'running', '',
			gen_random_uuid(), 'old-worker', now() + interval '1 minute'),
		($1, 'eyes', 'react', 'task/comment/9', 'eyes', 'task-followup', 'ambiguous', 'timeout', NULL, NULL, NULL),
		($1, 'unanswered', 'post-notice', 'task/7', 'unanswered', 'task-followup', 'pending', '', NULL, NULL, NULL),
		($1, 'dead', 'move-bucket', 'task/7', 'Done', 'task-implement', 'failed', 'gone', NULL, NULL, NULL),
		($1, 'github-eyes', 'react', 'github/sperano/gordon/c/3', 'eyes', 'pr-followup', 'pending', '',
			NULL, NULL, NULL),
		($1, 'failed-notice', 'post-notice', 'task/7', 'failed', 'task-implement', 'pending', '', NULL, NULL, NULL),
		($1, 'github-unanswered', 'post-notice', 'github/sperano/gordon/pr/3', 'unanswered', 'pr-followup',
			'running', '', gen_random_uuid(), 'old-worker', now() + interval '1 minute')`,
		inbox)

	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"bucket":        "done||false|true",
		"projection":    "done||false|true",
		"eyes":          "done||false|true",
		"unanswered":    "done||false|true",
		"dead":          "failed|gone|false|false",
		"github-eyes":   "pending||false|false",
		"failed-notice": "pending||false|false",
		// The unanswered clause is limited to task targets: another
		// target's keeps its state and its lease.
		"github-unanswered": "running||true|false",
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

// retiredActionStates is each action's state, last error, whether it is
// leased and whether it has a finished time, by key.
func retiredActionStates(t *testing.T, dbURL string) map[string]string {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT key, state || '|' || last_error || '|' ||
			(lease_token IS NOT NULL OR lease_owner IS NOT NULL OR lease_until IS NOT NULL) || '|' ||
			(finished_at IS NOT NULL)
		FROM actions`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for rows.Next() {
		var key, row string
		if err := rows.Scan(&key, &row); err != nil {
			t.Fatal(err)
		}
		out[key] = row
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
