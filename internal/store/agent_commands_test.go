package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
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
	assertNoAgentGo(t, conn, ws)
	move := event.Command{Key: "mcp-move_task-r1", Task: 2080, Name: event.CommandMove, Project: "dummy"}
	if key, dup, err := ws.AcceptAgentCommand(ctx, move); err != nil || dup || key != "command/task/2080/mcp-move_task-r1" {
		t.Fatalf("agent move = %q, %t, %v; want stored", key, dup, err)
	}
	rel := event.Command{Key: "mcp-set_relation-r1", Task: 2080, Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2081}}
	if key, dup, err := ws.AcceptAgentCommand(ctx, rel); err != nil || dup || key != "command/task/2080/mcp-set_relation-r1" {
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
		if _, _, err := ws.AcceptAgentCommand(ctx, c); err == nil {
			t.Errorf("AcceptAgentCommand(%s) stored it", name)
		}
	}
}

// pastOldTaskLimit is one more agent command on a task than the
// removed hourly limit of 120 let a run store.
const pastOldTaskLimit = 121

// TestAgentCommandsUnlimited: a task's agents store every distinct
// command they send, however many came before it, and a repeated key
// still answers dup without a second row.
func TestAgentCommandsUnlimited(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	for i := range pastOldTaskLimit {
		c := agentFlag
		c.Key = fmt.Sprintf("mcp-set_flag-r%d", i)
		if _, dup, err := owner.AcceptAgentCommand(ctx, c); err != nil || dup {
			t.Fatalf("command %d = %t, %v; want stored", i, dup, err)
		}
	}
	repeat := agentFlag
	repeat.Key = "mcp-set_flag-r0"
	if key, dup, err := owner.AcceptAgentCommand(ctx, repeat); err != nil || !dup || key != "command/task/2080/mcp-set_flag-r0" {
		t.Fatalf("repeat = %q, %t, %v; want a duplicate", key, dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key LIKE 'command/task/2080/mcp-set_flag-%'`); got != pastOldTaskLimit {
		t.Fatalf("stored %d commands, want %d", got, pastOldTaskLimit)
	}
}

// TestFiledByAgentsOf: only a create-task's key whose command key is the
// filer's own, through the tool, counts as filed by that task's agents.
func TestFiledByAgentsOf(t *testing.T) {
	filed := store.CreateKey(store.CreateTask, "3/"+store.AgentFiledTaskKey("create_task", 7, "r1"))
	for key, want := range map[string]bool{
		filed:                                 true,
		"task:3/mcp-create_task-17-r1":        false,
		"task:3/mcp-create_task-71-r1":        false,
		"task:3/mcp-create_subtasks-7-r1":     false,
		"subtask:3/mcp-create_task-7-r1":      false,
		"task:mcp-create_task-7-r1":           false,
		"task:3/command/mcp-create_task-7-r1": false,
		"":                                    false,
	} {
		if got := store.FiledByAgentsOf(key, "create_task", 7); got != want {
			t.Errorf("%q: %v, want %v", key, got, want)
		}
	}
}
