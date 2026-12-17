package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestGrantWorkerRecordsSubtasksAndWakes: under its grants the worker
// records proposals, links and decides them, records a wake, fires it
// and passes the backstop; the web role reads what the pages show and
// writes none of it.
func TestGrantWorkerRecordsSubtasksAndWakes(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, web := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: web}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	completeAs(t, owner, ws, "k1", proposals("k1", subtaskParent, true, approved, proposed))
	sub := link(t, ws, dbURL, "k1", 0, route.StatusRunning)
	completeAs(t, owner, ws, "r", decide("r", false))
	if _, err := ws.CloseSeeded(ctx, []int64{sub}, store.StatusDone); err != nil {
		t.Fatal(err)
	}
	if got := wakeCommands(t, dbURL); len(got) != 1 {
		t.Fatalf("wake commands %v, want one", got)
	}
	if _, err := ws.FirePendingWakes(ctx, 10); err != nil {
		t.Fatalf("worker backstop: %v", err)
	}
	wr, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wr.Close()
	have, err := wr.AgentSubtasksOf(ctx, subtaskParent)
	if err != nil || len(have.Items) != 2 || have.Wake != nil {
		t.Fatalf("web AgentSubtasksOf = %+v, %v; want both, the wake fired", have, err)
	}
	if p, err := wr.ProposalOf(ctx, sub); err != nil || p.ID == 0 || p.Parent != subtaskParent ||
		p.State != route.ProposalApproved {
		t.Fatalf("web ProposalOf = %+v, %v; want the approved proposal of %d", p, err, subtaskParent)
	}
	if p, err := wr.ProposalOf(ctx, subtaskParent); err != nil || p != (store.OwnProposal{}) {
		t.Fatalf("web ProposalOf(parent) = %+v, %v; want none", p, err)
	}
	conn := connect(t, storetest.WithUser(t, dbURL, web, rolePassword))
	for _, q := range []string{`UPDATE agent_subtasks SET state = 'approved'`, `DELETE FROM subtask_wakes`,
		`INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state)
			VALUES (1, 'x', 'x', 0, 'x', 'do', 'approved')`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
	wconn := connect(t, storetest.WithUser(t, dbURL, worker, rolePassword))
	for _, q := range []string{`UPDATE agent_subtasks SET parent = 1`, `UPDATE agent_subtasks SET blocked_by = '{}'`,
		`DELETE FROM agent_subtasks`, `DELETE FROM subtask_wakes`, `UPDATE subtask_wakes SET parent = 1`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
}

// connect is a connection as dbURL's user, closed at the test's end.
func connect(t *testing.T, dbURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) }) //nolint:errcheck // best effort
	return conn
}
