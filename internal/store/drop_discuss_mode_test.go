package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// dropDiscussMode is the v2 migration that retires the discuss (plan)
// task mode.
const dropDiscussMode = "202612170659_drop_discuss_mode.sql"

// seedDiscussRows inserts, into a database whose checks admit discuss,
// tasks, agent subtasks and project defaults in discuss and in do: the
// rows the migration and RetireDiscussRows rewrite, and the ones they
// leave alone. It reports how many rows are in discuss.
func seedDiscussRows(t *testing.T, dbURL string) int {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', 'Plan', 'backlog', 'discuss'), ('gordon', 'Do', 'backlog', 'do'),
			('gordon', 'Created', 'backlog', 'discuss'), ('gordon', 'Started', 'running', 'discuss'),
			('gordon', 'Queued', 'queued', 'discuss')`)
	storetest.Exec(t, dbURL, `INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state, subtask,
			decided_by, decided_at)
		VALUES (1, 'b/0', 'b', 0, 'Plan', 'discuss', 'approved', NULL, 'eric', now()),
			(1, 'b/1', 'b', 1, 'Do', 'do', 'proposed', NULL, '', NULL),
			(1, 'b/2', 'b', 2, 'Created', 'discuss', 'approved',
				(SELECT task_key FROM tasks WHERE title = 'Created'), 'eric', now()),
			(1, 'b/3', 'b', 3, 'Started', 'discuss', 'approved',
				(SELECT task_key FROM tasks WHERE title = 'Started'), 'eric', now()),
			(1, 'b/4', 'b', 4, 'Rejected', 'discuss', 'rejected', NULL, 'eric', now()),
			(1, 'b/5', 'b', 5, 'Approved do', 'do', 'approved', NULL, 'eric', now()),
			(1, 'b/6', 'b', 6, 'Queued', 'discuss', 'approved',
				(SELECT task_key FROM tasks WHERE title = 'Queued'), 'eric', now())`)
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('planned', 'claude-opus', 'discuss', 1), ('doing', 'claude-opus', 'do', 1)`)
	const discussTasks, discussSubtasks, discussDefaults = 4, 5, 1
	return discussTasks + discussSubtasks + discussDefaults
}

// assertDiscussRetired checks the rows seedDiscussRows inserted once
// rewritten: every mode is do; the approved discuss subtasks not started
// (b/0 without a task, b/2 with one in the backlog, b/6 with one queued)
// are proposed with their decision cleared; the started one (b/3), the
// rejected one and the do rows keep their state and decision.
func assertDiscussRetired(t *testing.T, dbURL string) {
	t.Helper()
	for _, c := range []struct{ query, want string }{
		{`SELECT mode FROM tasks WHERE title = 'Plan'`, "do"},
		{`SELECT mode FROM tasks WHERE title = 'Do'`, "do"},
		{`SELECT string_agg(mode, ',' ORDER BY position) FROM agent_subtasks WHERE batch = 'b'`, "do,do,do,do,do,do,do"},
		{`SELECT default_mode FROM project_settings WHERE project = 'planned'`, "do"},
		{`SELECT default_mode FROM project_settings WHERE project = 'doing'`, "do"},
	} {
		var mode string
		storetest.QueryRow(t, dbURL, c.query, nil, &mode)
		if mode != c.want {
			t.Errorf("%s = %q, want %q", c.query, mode, c.want)
		}
	}
	var states, deciders []string
	var decided []bool
	storetest.QueryRow(t, dbURL, `SELECT array_agg(state ORDER BY position), array_agg(decided_by ORDER BY position),
		array_agg(decided_at IS NOT NULL ORDER BY position) FROM agent_subtasks WHERE batch = 'b'`, nil,
		&states, &deciders, &decided)
	wantStates := []string{"proposed", "proposed", "proposed", "approved", "rejected", "approved", "proposed"}
	wantDeciders := []string{"", "", "", "eric", "eric", "eric", ""}
	wantDecided := []bool{false, false, false, true, true, true, false}
	if !slices.Equal(states, wantStates) || !slices.Equal(deciders, wantDeciders) || !slices.Equal(decided, wantDecided) {
		t.Errorf("subtasks %v %v %v, want %v %v %v", states, deciders, decided, wantStates, wantDeciders, wantDecided)
	}
}

// TestDropDiscussModeRewritesRows: a task, an agent subtask and a
// project default in discuss become do; rows in do are untouched. An
// approved discuss subtask not started (no task row, or one in the
// backlog or queued, its start waiting) goes back to proposed, its
// decision cleared, so the owner approves the implementation run it
// would now get; one whose task started, and every do subtask, keeps
// its state and decision.
func TestDropDiscussModeRewritesRows(t *testing.T) {
	_, _, dbURL := migratedFromBefore(t, dropDiscussMode, func(dbURL string) { seedDiscussRows(t, dbURL) })
	assertDiscussRetired(t, dbURL)
}

// TestDropDiscussModeKeepsDiscussAdmitted: once migrated, each of the
// three columns' check constraint still takes discuss, so a pod of the
// previous release writes what it did during the rollout; every other
// mode is still taken too.
func TestDropDiscussModeKeepsDiscussAdmitted(t *testing.T) {
	_, conn, _ := migratedFromBefore(t, dropDiscussMode, func(string) {})
	for _, insert := range []string{
		`INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'T', 'backlog', 'discuss')`,
		`INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'A', 'backlog', 'ansible-apply')`,
		`INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state)
			VALUES (1, 'b/0', 'b', 0, 'T', 'discuss', 'proposed')`,
		`INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state)
			VALUES (1, 'b/1', 'b', 1, 'D', 'do', 'proposed')`,
		`INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
			VALUES ('p', 'claude-opus', 'discuss', 1)`,
		`INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
			VALUES ('q', 'claude-opus', 'ask', 1)`,
	} {
		if _, err := conn.Exec(ctx, insert); err != nil {
			t.Errorf("%s: %v", insert, err)
		}
	}
	// A mode no release ever wrote is still refused.
	_, err := conn.Exec(ctx, `INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'P', 'backlog', 'plan')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "tasks_mode_check" {
		t.Errorf("mode plan: %v, want tasks_mode_check's violation", err)
	}
}

// TestRetireDiscussRows: the worker's start rewrites the discuss rows a
// pod of the previous release wrote after the migration as the
// migration did, reports how many rows it rewrote, and a second call
// rewrites nothing.
func TestRetireDiscussRows(t *testing.T) {
	s, dbURL := storetest.Open(t)
	want := seedDiscussRows(t, dbURL)
	if n, err := s.RetireDiscussRows(ctx); err != nil || n != want {
		t.Fatalf("RetireDiscussRows = %d, %v; want %d rows", n, err, want)
	}
	assertDiscussRetired(t, dbURL)
	if n, err := s.RetireDiscussRows(ctx); err != nil || n != 0 {
		t.Fatalf("second RetireDiscussRows = %d, %v; want none", n, err)
	}
}

// TestGrantWorkerRetiresDiscussRows: under its grants the worker
// rewrites the discuss rows of the three tables.
func TestGrantWorkerRetiresDiscussRows(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	want := seedDiscussRows(t, dbURL)
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if n, err := ws.RetireDiscussRows(ctx); err != nil || n != want {
		t.Fatalf("worker RetireDiscussRows = %d, %v; want %d rows", n, err, want)
	}
	assertDiscussRetired(t, dbURL)
}
