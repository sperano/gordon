package store_test

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// agentRow is a command row of task 5 with headers, carrying c.
type agentRow struct {
	headers map[string]string
	c       event.Command
}

// insertCommandRow inserts r's row on conn as written by hand (not
// through AcceptAgentCommand, which refuses the forged ones first).
func insertCommandRow(conn *pgx.Conn, key string, r agentRow) error {
	body, err := json.Marshal(r.c)
	if err != nil {
		return err
	}
	k := "command/task/5/" + key
	_, err = conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('command', $1, $1, 'command/task', '', $2, $3)`, k, r.headers, body)
	return err
}

// TestGrantWorkerInsertPolicyRefusesForgedAgentRows: as the worker role,
// the inbox insert policy (workerInsertCondition) refuses an agent-header
// row carrying the owner's approve-subtasks or reject-subtasks or
// Gordon's own wake, and a row carrying both the agent and the synthetic
// header (whichever command), while it admits an agent row carrying an
// agent command and a synthetic row that is no agent's.
func TestGrantWorkerInsertPolicyRefusesForgedAgentRows(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, storetest.WithUser(t, dbURL, worker, rolePassword))
	agent := map[string]string{event.AgentCommandHeader: "mcp"}
	both := map[string]string{event.AgentCommandHeader: "mcp", store.SyntheticHeader: "start"}
	synthetic := map[string]string{store.SyntheticHeader: "start"}
	flag := agentFlag
	flag.Task = 5
	for name, r := range map[string]agentRow{
		"agent approve-subtasks": {agent, event.Command{Task: 5, Name: event.CommandApproveSubtasks, Proposals: []int64{1}}},
		"agent reject-subtasks":  {agent, event.Command{Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{1}}},
		"agent wake":             {agent, event.Command{Task: 5, Name: event.CommandWake, Wake: 1}},
		"synthetic agent":        {both, flag},
		"synthetic agent wake":   {both, event.Command{Task: 5, Name: event.CommandWake, Wake: 1}},
	} {
		if err := insertCommandRow(conn, "forged-"+name, r); !denied(err) {
			t.Errorf("worker insert of a %s row = %v, want permission denied", name, err)
		}
	}
	for name, r := range map[string]agentRow{"agent set-flag": {agent, flag},
		"synthetic start": {synthetic, event.Command{Task: 5, Name: event.CommandStart}}} {
		if err := insertCommandRow(conn, "ok-"+name, r); err != nil {
			t.Errorf("worker insert of a %s row = %v, want it stored", name, err)
		}
	}
}
