package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store/storetest"
)

// dropDiscussMode is the v2 migration that retires the discuss (plan)
// task mode.
const dropDiscussMode = "202612170659_drop_discuss_mode.sql"

// TestDropDiscussModeRewritesRows: a task, an agent subtask and a
// project default in discuss become do; rows in do are untouched.
func TestDropDiscussModeRewritesRows(t *testing.T) {
	_, _, dbURL := migratedFromBefore(t, dropDiscussMode, func(dbURL string) {
		storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode)
			VALUES ('gordon', 'Plan', 'backlog', 'discuss'), ('gordon', 'Do', 'backlog', 'do')`)
		storetest.Exec(t, dbURL, `INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state)
			VALUES (1, 'b/0', 'b', 0, 'Plan', 'discuss', 'approved'), (1, 'b/1', 'b', 1, 'Do', 'do', 'proposed')`)
		storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
			VALUES ('planned', 'claude-opus', 'discuss', 1), ('doing', 'claude-opus', 'do', 1)`)
	})
	for _, c := range []struct{ query, want string }{
		{`SELECT mode FROM tasks WHERE title = 'Plan'`, "do"},
		{`SELECT mode FROM tasks WHERE title = 'Do'`, "do"},
		{`SELECT mode FROM agent_subtasks WHERE key = 'b/0'`, "do"},
		{`SELECT mode FROM agent_subtasks WHERE key = 'b/1'`, "do"},
		{`SELECT default_mode FROM project_settings WHERE project = 'planned'`, "do"},
		{`SELECT default_mode FROM project_settings WHERE project = 'doing'`, "do"},
	} {
		var mode string
		storetest.QueryRow(t, dbURL, c.query, nil, &mode)
		if mode != c.want {
			t.Errorf("%s = %q, want %q", c.query, mode, c.want)
		}
	}
	// Approval states and the other rows are kept as they were.
	var states []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(state ORDER BY position) FROM agent_subtasks WHERE batch = 'b'`, nil, &states)
	if len(states) != 2 || states[0] != "approved" || states[1] != "proposed" {
		t.Errorf("subtask states %v, want [approved proposed]", states)
	}
}

// TestDropDiscussModeRefusesDiscuss: once migrated, each of the three
// columns' check constraint refuses the value, by name.
func TestDropDiscussModeRefusesDiscuss(t *testing.T) {
	_, conn, _ := migratedFromBefore(t, dropDiscussMode, func(string) {})
	for _, c := range []struct{ insert, constraint string }{
		{`INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'T', 'backlog', 'discuss')`, "tasks_mode_check"},
		{`INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state)
			VALUES (1, 'b/0', 'b', 0, 'T', 'discuss', 'proposed')`, "agent_subtasks_mode_check"},
		{`INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
			VALUES ('p', 'claude-opus', 'discuss', 1)`, "project_settings_default_mode_check"},
	} {
		_, err := conn.Exec(ctx, c.insert)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.ConstraintName != c.constraint {
			t.Errorf("%s: %v, want %s's violation", c.constraint, err, c.constraint)
		}
	}
	// Every other mode is still taken.
	for _, insert := range []string{
		`INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'T', 'backlog', 'ansible-apply')`,
		`INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state) VALUES (1, 'b/0', 'b', 0, 'T', 'do', 'proposed')`,
		`INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots) VALUES ('p', 'claude-opus', 'ask', 1)`,
	} {
		if _, err := conn.Exec(ctx, insert); err != nil {
			t.Errorf("%s: %v", insert, err)
		}
	}
}
