package store_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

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
	key, dup, err := ws.AcceptAgentCommand(ctx, agentFlag)
	if err != nil || dup || key != "command/task/2080/mcp-set_flag-r1" {
		t.Fatalf("first = %q, %t, %v", key, dup, err)
	}
	if _, dup, err := ws.AcceptAgentCommand(ctx, agentFlag); err != nil || !dup {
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
}
