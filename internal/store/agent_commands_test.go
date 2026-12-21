package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

var agentFlag = event.Command{Key: "mcp-set_flag-r1", Task: 2080, Name: event.CommandSetFlag,
	Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}

// TestAgentCommandDelivery: an agent command is a command delivery the
// router parses back, marked with the agent command header.
func TestAgentCommandDelivery(t *testing.T) {
	d, err := store.AgentCommand(agentFlag)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != event.SourceCommand || d.DeliveryKey != "command/task/2080/mcp-set_flag-r1" ||
		d.RequestKey != d.DeliveryKey || d.Kind != event.CommandTask || d.Scope != "" ||
		!reflect.DeepEqual(d.Headers, map[string]string{event.AgentCommandHeader: "mcp"}) {
		t.Fatalf("delivery %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(ev.Command, &agentFlag) {
		t.Fatalf("parsed %+v, %v; want the command back", ev.Command, err)
	}
	bad := agentFlag
	bad.Flag = nil
	if _, err := store.AgentCommand(bad); !errors.Is(err, event.ErrMalformed) {
		t.Fatalf("set-flag without a flag: %v, want ErrMalformed", err)
	}
}

// TestWorkerAcceptsAgentCommands: the worker role stores an agent
// command once by its key; its insert policy refuses a command row
// without the agent command header (an owner's command).
func TestWorkerAcceptsAgentCommands(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	key, dup, err := ws.AcceptAgentCommand(ctx, agentFlag, store.RunBudget)
	if err != nil || dup || key != "command/task/2080/mcp-set_flag-r1" {
		t.Fatalf("first = %q, %t, %v", key, dup, err)
	}
	if _, dup, err := ws.AcceptAgentCommand(ctx, agentFlag, store.RunBudget); err != nil || !dup {
		t.Fatalf("again = %t, %v; want a duplicate", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE source = 'command' AND headers ? $1`, event.AgentCommandHeader); got != 1 {
		t.Fatalf("%d agent commands stored, want 1", got)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	body, _ := json.Marshal(event.Command{Key: "k", Task: 5, Name: event.CommandClose})
	if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ('command', 'command/task/5/k', 'command/task/5/k', 'command/task', '', '{}', $1)`, body); !denied(err) {
		t.Fatalf("worker insert of an owner's command = %v, want permission denied", err)
	}
	assertNoAgentGo(t, conn, ws)
	move := event.Command{Key: "mcp-move_task-r1", Task: 2080, Name: event.CommandMove, Project: "dummy"}
	if key, dup, err := ws.AcceptAgentCommand(ctx, move, store.RunBudget); err != nil || dup || key != "command/task/2080/mcp-move_task-r1" {
		t.Fatalf("agent move = %q, %t, %v; want stored", key, dup, err)
	}
	rel := event.Command{Key: "mcp-set_relation-r1", Task: 2080, Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2081}}
	if key, dup, err := ws.AcceptAgentCommand(ctx, rel, store.RunBudget); err != nil || dup || key != "command/task/2080/mcp-set_relation-r1" {
		t.Fatalf("agent set-relation = %q, %t, %v; want stored", key, dup, err)
	}
}

// assertNoAgentGo: the worker role (whose connection serves the agents'
// MCP tools) can store no go or no-go on proposals and no wake, even
// with the agent command header: the insert policy admits an agent row
// only for an agent command, and AcceptAgentCommand refuses the others.
func assertNoAgentGo(t *testing.T, conn *pgx.Conn, ws *store.Store) {
	t.Helper()
	for _, name := range []event.CommandName{event.CommandApproveSubtasks, event.CommandRejectSubtasks,
		event.CommandWake} {
		c := event.Command{Key: "mcp-forged-" + string(name), Task: 5, Name: name}
		if name == event.CommandWake {
			c.Wake = 1
		}
		body, _ := json.Marshal(c)
		key := "command/task/5/" + c.Key
		if _, err := conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			VALUES ('command', $1, $1, 'command/task', '', jsonb_build_object($2::text, 'mcp'), $3)`,
			key, event.AgentCommandHeader, body); !denied(err) {
			t.Errorf("worker insert of an agent's %s = %v, want permission denied", name, err)
		}
		if _, _, err := ws.AcceptAgentCommand(ctx, c, store.RunBudget); err == nil {
			t.Errorf("AcceptAgentCommand(%s) stored it", name)
		}
	}
}

// agentLimit is the per-task limit TestAgentCommandLimit sets.
const agentLimit = 2

// TestAgentCommandLimit: a task's agent commands within the window count
// toward its limit (an older one, another task's, and an owner's command
// row without the agent header, even with an agent-like key, do not); past it a new one is refused with ErrAgentCommandLimit
// and not stored, while a repeated key still answers dup.
func TestAgentCommandLimit(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	flag := func(task int64, key string) event.Command {
		c := agentFlag
		c.Task, c.Key = task, key
		return c
	}
	if _, _, err := owner.Accept(ctx, store.Delivery{Source: event.SourceCommand, DeliveryKey: "command/task/2080/mcp-set_flag-owner",
		RequestKey: "command/task/2080/mcp-set_flag-owner", Kind: event.CommandTask, Headers: map[string]string{}, Body: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []event.Command{flag(2080, "mcp-set_flag-old"), flag(2081, "mcp-set_flag-r1")} {
		if _, dup, err := owner.AcceptAgentCommand(ctx, c, store.RunBudget); err != nil || dup {
			t.Fatalf("%s = %t, %v", c.DeliveryKey(), dup, err)
		}
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE inbox SET received_at = now() - make_interval(secs => $1)
		WHERE delivery_key = 'command/task/2080/mcp-set_flag-old'`, (store.AgentCommandWindow + time.Minute).Seconds()); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"mcp-set_flag-r1", "mcp-set_flag-r2"} {
		if _, dup, err := owner.AcceptAgentCommandWithin(ctx, flag(2080, key), agentLimit); err != nil || dup {
			t.Fatalf("%s within the limit = %t, %v; want stored", key, dup, err)
		}
	}
	key, dup, err := owner.AcceptAgentCommandWithin(ctx, flag(2080, "mcp-set_flag-r3"), agentLimit)
	if !errors.Is(err, store.ErrAgentCommandLimit) || dup || key != "command/task/2080/mcp-set_flag-r3" {
		t.Fatalf("past the limit = %q, %t, %v; want ErrAgentCommandLimit", key, dup, err)
	}
	if _, dup, err := owner.AcceptAgentCommandWithin(ctx, flag(2080, "mcp-set_flag-r1"), agentLimit); err != nil || !dup {
		t.Fatalf("repeat past the limit = %t, %v; want a duplicate", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = 'command/task/2080/mcp-set_flag-r3'`); got != 0 {
		t.Fatalf("refused command stored %d times", got)
	}
}

// TestAgentCommandLimitSerializesPerTask: a call waits on its task's
// agent command lock and counts the rows committed under it, so
// concurrent calls of one task cannot overshoot the limit together,
// while another task's call, made in the test goroutine while that
// lock is held, is stored without waiting on it.
func TestAgentCommandLimitSerializesPerTask(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		store.AgentCommandLockPrefix+"2080"); err != nil {
		t.Fatal(err)
	}
	waiting := agentFlag
	waiting.Key = "mcp-set_flag-waiting"
	done := make(chan error, 1)
	go func() {
		_, _, err := owner.AcceptAgentCommandWithin(ctx, waiting, agentLimit)
		done <- err
	}()
	waitForLockWaiter(t, dbURL)
	other := agentFlag
	other.Task = 2081
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	key, dup, err := owner.AcceptAgentCommandWithin(guarded, other, agentLimit)
	if errors.Is(err, context.DeadlineExceeded) || guarded.Err() != nil {
		t.Fatalf("other task's call waited on task 2080's lock: %v", err)
	}
	if err != nil || dup || key != "command/task/2081/mcp-set_flag-r1" {
		t.Fatalf("other task's call under 2080's lock = %q, %t, %v; want stored", key, dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = 'command/task/2081/mcp-set_flag-r1'`); got != 1 {
		t.Fatalf("other task's command stored %d times, want 1", got)
	}
	for _, key := range []string{"mcp-set_flag-a", "mcp-set_flag-b"} {
		d, err := store.AgentCommand(event.Command{Key: key, Task: 2080, Name: agentFlag.Name, Flag: agentFlag.Flag})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind),
			d.Scope, d.Headers, d.Body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, store.ErrAgentCommandLimit) {
		t.Fatalf("call waiting on the lock = %v, want ErrAgentCommandLimit", err)
	}
}
