package store_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// triageTask is the cluster triage identity's create-task under key in
// project.
func triageTask(project, key string) event.Command {
	return event.Command{Key: key, Name: event.CommandCreateTask, Project: project,
		NewTask: &event.CommandNewTask{Title: "CrashLoop", Origin: event.OriginClusterTriage}}
}

// TestAgentProjectCommandDelivery: an agent's create-task, with or
// without an origin, is a project command delivery the router parses
// back; one that sends its task, or a task command no agent sends, is
// refused before it is stored.
func TestAgentProjectCommandDelivery(t *testing.T) {
	c := triageTask("sillage", "mcp-file_triage_task-r1")
	d, err := store.AgentCommand(c)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != event.SourceCommand || d.DeliveryKey != "command/project/sillage/mcp-file_triage_task-r1" ||
		d.RequestKey != d.DeliveryKey || d.Kind != event.CommandProject ||
		!reflect.DeepEqual(d.Headers, map[string]string{event.AgentCommandHeader: "mcp"}) {
		t.Fatalf("delivery %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(ev.Command, &c) {
		t.Fatalf("parsed %+v, %v; want the command back", ev.Command, err)
	}
	plain := triageTask("sillage", "mcp-create_task-r2")
	plain.NewTask.Origin = ""
	if d, err := store.AgentCommand(plain); err != nil || d.DeliveryKey != "command/project/sillage/mcp-create_task-r2" {
		t.Errorf("create-task without an origin: %+v, %v; want it stored", d, err)
	}
	sent := triageTask("sillage", "mcp-create_task-r3")
	sent.NewTask.Send = true
	if _, err := store.AgentCommand(sent); !errors.Is(err, event.ErrMalformed) {
		t.Errorf("create-task that sends: %v, want ErrMalformed", err)
	}
	if _, err := store.AgentCommand(event.Command{Key: "mcp-k", Task: 5, Name: event.CommandClose}); !errors.Is(err, event.ErrMalformed) {
		t.Errorf("close: %v, want ErrMalformed", err)
	}
}

// TestWorkerAcceptsAgentProjectCommands: the worker role stores an
// agent's create-task once by its key.
func TestWorkerAcceptsAgentProjectCommands(t *testing.T) {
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
	c := triageTask("sillage", "mcp-file_triage_task-r1")
	key, dup, err := ws.AcceptAgentCommand(ctx, c)
	if err != nil || dup || key != "command/project/sillage/mcp-file_triage_task-r1" {
		t.Fatalf("first = %q, %t, %v", key, dup, err)
	}
	if _, dup, err := ws.AcceptAgentCommand(ctx, c); err != nil || !dup {
		t.Fatalf("again = %t, %v; want a duplicate", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE kind = 'command/project' AND headers ? $1`,
		event.AgentCommandHeader); got != 1 {
		t.Fatalf("%d agent project commands stored, want 1", got)
	}
}

// TestGrantWorkerInsertPolicyOnProjectRows: as the worker role, the
// inbox insert policy admits an agent's create-task under an agent's key
// only: not under another key, not without the agent header, not as a
// task row, and no other command as a project row.
func TestGrantWorkerInsertPolicyOnProjectRows(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, storetest.WithUser(t, dbURL, worker, rolePassword))
	agent := `{"` + event.AgentCommandHeader + `": "mcp"}`
	insert := func(key, kind, headers string, c event.Command) error {
		body, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		_, err = conn.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			VALUES ('command', $1, $1, $2, '', $3::jsonb, $4)`, key, kind, headers, body)
		return err
	}
	create := triageTask("sillage", "mcp-x")
	closeCmd := event.Command{Key: "mcp-x", Task: 5, Name: event.CommandClose}
	for _, c := range []struct {
		name, key, kind, headers string
		c                        event.Command
	}{
		{"a web key", "command/project/sillage/web-x", "command/project", agent, create},
		{"no agent header", "command/project/sillage/mcp-x", "command/project", `{}`, create},
		{"a task row", "command/task/5/mcp-x", "command/task", agent, create},
		{"another command", "command/project/sillage/mcp-y", "command/project", agent, closeCmd},
	} {
		if err := insert(c.key, c.kind, c.headers, c.c); !denied(err) {
			t.Errorf("worker insert with %s = %v, want permission denied", c.name, err)
		}
	}
	if err := insert("command/project/sillage/mcp-x", "command/project", agent, create); err != nil {
		t.Errorf("worker insert of an agent's create-task = %v, want it stored", err)
	}
}

// TestAgentProjectCommandLimit: an agent's create-tasks in every project
// count toward one limit, apart from the tasks' own agent commands;
// past it a new one is refused and not stored, while a repeated key
// still answers dup.
func TestAgentProjectCommandLimit(t *testing.T) {
	owner, _ := storetest.Open(t)
	flag := agentFlag
	flag.Key = "mcp-set_flag-limit"
	if _, _, err := owner.AcceptAgentCommandWithin(ctx, flag, agentLimit); err != nil {
		t.Fatal(err)
	}
	for _, c := range []event.Command{triageTask("sillage", "mcp-file_triage_task-a"),
		triageTask("gordon", "mcp-file_triage_task-b")} {
		if _, dup, err := owner.AcceptAgentCommandWithin(ctx, c, agentLimit); err != nil || dup {
			t.Fatalf("%s within the limit = %t, %v; want stored", c.DeliveryKey(), dup, err)
		}
	}
	key, dup, err := owner.AcceptAgentCommandWithin(ctx, triageTask("gordon", "mcp-file_triage_task-c"), agentLimit)
	if !errors.Is(err, store.ErrAgentCommandLimit) || dup || key != "command/project/gordon/mcp-file_triage_task-c" {
		t.Fatalf("past the limit = %q, %t, %v; want ErrAgentCommandLimit", key, dup, err)
	}
	if _, dup, err := owner.AcceptAgentCommandWithin(ctx, triageTask("sillage", "mcp-file_triage_task-a"), agentLimit); err != nil || !dup {
		t.Fatalf("repeat past the limit = %t, %v; want a duplicate", dup, err)
	}
}

// TestAgentProjectCommandDefaultLimit: AcceptAgentCommand counts a
// project command against MaxAgentProjectCommands, 20, not the tasks'
// limit: the 20th is stored and the 21st refused.
func TestAgentProjectCommandDefaultLimit(t *testing.T) {
	const projectLimit = 20
	owner, _ := storetest.Open(t)
	for i := range projectLimit {
		c := triageTask("sillage", "mcp-file_triage_task-d"+strconv.Itoa(i))
		if _, dup, err := owner.AcceptAgentCommand(ctx, c); err != nil || dup {
			t.Fatalf("command %d = %t, %v; want stored", i+1, dup, err)
		}
	}
	_, dup, err := owner.AcceptAgentCommand(ctx, triageTask("sillage", "mcp-file_triage_task-over"))
	if !errors.Is(err, store.ErrAgentCommandLimit) || dup {
		t.Fatalf("command %d = %t, %v; want ErrAgentCommandLimit", projectLimit+1, dup, err)
	}
}

// TestAgentProjectCommandLimitPerTool: each MCP tool's project commands
// count against their own limit: the triage's filed tasks leave the task
// agents' create_task room whole, and a key whose tool differs only
// where the tool name has an underscore (a LIKE wildcard) is not counted
// with it.
func TestAgentProjectCommandLimitPerTool(t *testing.T) {
	owner, _ := storetest.Open(t)
	for _, c := range []event.Command{triageTask("gordon", "mcp-file_triage_task-a"),
		triageTask("gordon", "mcp-file_triage_task-b"), triageTask("gordon", "mcp-createXtask-a"),
		triageTask("gordon", "mcp-createXtask-b")} {
		if _, dup, err := owner.AcceptAgentCommandWithin(ctx, c, agentLimit); err != nil || dup {
			t.Fatalf("%s = %t, %v; want stored", c.DeliveryKey(), dup, err)
		}
	}
	for _, key := range []string{"mcp-create_task-a", "mcp-create_task-b"} {
		c := triageTask("sillage", key)
		c.NewTask.Origin = ""
		if _, dup, err := owner.AcceptAgentCommandWithin(ctx, c, agentLimit); err != nil || dup {
			t.Fatalf("%s = %t, %v; want stored within create_task's own limit", c.DeliveryKey(), dup, err)
		}
	}
	over := triageTask("sillage", "mcp-create_task-c")
	over.NewTask.Origin = ""
	if _, _, err := owner.AcceptAgentCommandWithin(ctx, over, agentLimit); !errors.Is(err, store.ErrAgentCommandLimit) {
		t.Fatalf("create_task past its limit = %v, want ErrAgentCommandLimit", err)
	}
}
