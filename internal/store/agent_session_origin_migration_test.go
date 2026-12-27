package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/store/storetest"
)

// agentSessionOrigin is the migration adding agent_sessions.origin.
const agentSessionOrigin = "202612270539_agent_session_origin.sql"

// preOriginUID keys a run's row stored before the origin column existed.
const preOriginUID = "3f8e2a4c-1b2d-4e5f-8a9b-0c1d2e3f4a5d"

// TestAgentSessionOriginChecksEndValidated: a run's row stored before
// the migration becomes a 'run' row, and both checks end validated.
func TestAgentSessionOriginChecksEndValidated(t *testing.T) {
	_, conn, _ := migratedFromBefore(t, agentSessionOrigin, func(dbURL string) {
		storetest.Exec(t, dbURL, `INSERT INTO agent_sessions
			(task_uid, task_key, run_name, session_id, body, bytes, sha256)
			VALUES ($1, 5, 'r', $2, '\x00', 1, decode(repeat('00', 32), 'hex'))`, preOriginUID, sessionID)
	})
	var origin string
	if err := conn.QueryRow(ctx, `SELECT origin FROM agent_sessions WHERE task_uid = $1`, preOriginUID).Scan(&origin); err != nil || origin != "run" {
		t.Fatalf("pre-existing row origin = %q, %v; want run", origin, err)
	}
	for _, name := range []string{"agent_sessions_origin_check", "agent_sessions_ask_key"} {
		var validated bool
		if err := conn.QueryRow(ctx, `SELECT convalidated FROM pg_constraint WHERE conname = $1`, name).Scan(&validated); err != nil || !validated {
			t.Errorf("%s validated = %v, %v; want true", name, validated, err)
		}
	}
}

// TestAgentSessionsRefuseABadOrigin: an ask row keyed by anything but its
// session id, and an origin other than run or ask, break their checks.
func TestAgentSessionsRefuseABadOrigin(t *testing.T) {
	_, conn, _ := migratedFromBefore(t, agentSessionOrigin, func(string) {})
	for _, c := range []struct{ origin, uid, constraint string }{
		{"ask", preOriginUID, "agent_sessions_ask_key"},
		{"bogus", askSessionID, "agent_sessions_origin_check"},
	} {
		_, err := conn.Exec(ctx, `INSERT INTO agent_sessions
			(task_uid, task_key, run_name, session_id, body, bytes, sha256, origin)
			VALUES ($1, 5, 'r', $2, '\x00', 1, decode(repeat('00', 32), 'hex'), $3)`, c.uid, askSessionID, c.origin)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != checkViolation || pgErr.ConstraintName != c.constraint {
			t.Errorf("insert of origin %s keyed %s = %v, want %s violated", c.origin, c.uid, err, c.constraint)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO agent_sessions
		(task_uid, task_key, run_name, session_id, body, bytes, sha256, origin)
		VALUES ($1, 5, 'r', $2, '\x00', 1, decode(repeat('00', 32), 'hex'), 'ask')`, askSessionID, askSessionID); err != nil {
		t.Fatalf("insert of an ask row keyed by its session id: %v", err)
	}
}
