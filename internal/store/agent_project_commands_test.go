package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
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

// pastOldProjectLimit is one more task the cluster triage files than the
// removed hourly limit of 60 let it file, all projects together.
const pastOldProjectLimit = 61

// TestTriageTasksUnlimited: the cluster triage files every task it
// sends, however many came before it in any project.
func TestTriageTasksUnlimited(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	for i := range pastOldProjectLimit {
		project := []string{"gordon", "sillage"}[i%2]
		c := triageTask(project, fmt.Sprintf("mcp-file_triage_task-%d", i))
		if _, dup, err := owner.AcceptAgentCommand(ctx, c); err != nil || dup {
			t.Fatalf("triage task %d = %t, %v; want stored", i, dup, err)
		}
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key LIKE 'command/project/%/mcp-file_triage_task-%'`); got != pastOldProjectLimit {
		t.Fatalf("stored %d triage tasks, want %d", got, pastOldProjectLimit)
	}
}

// filedTask is task filer's agents' create_task under request id id in
// project gordon.
func filedTask(filer int64, id string) event.Command {
	return event.Command{Key: store.AgentFiledTaskKey("create_task", filer, id), Name: event.CommandCreateTask,
		Project: "gordon", NewTask: &event.CommandNewTask{Title: "Follow-up"}}
}

// pastOldFilerLimit is one more task filed from one task than the
// removed hourly limit of 15 let a run file.
const pastOldFilerLimit = 16

// TestAgentFiledTasksUnlimited: the agents of one task file every task
// they send, however many came before it, and a repeated request id
// still answers dup.
func TestAgentFiledTasksUnlimited(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	for i := range pastOldFilerLimit {
		if _, dup, err := owner.AcceptAgentFiledTask(ctx, filedTask(5, strconv.Itoa(i)), 5); err != nil || dup {
			t.Fatalf("filed task %d = %t, %v; want stored", i, dup, err)
		}
	}
	if _, dup, err := owner.AcceptAgentFiledTask(ctx, filedTask(5, "0"), 5); err != nil || !dup {
		t.Fatalf("repeat = %t, %v; want a duplicate", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key LIKE 'command/project/%/mcp-create_task-5-%'`); got != pastOldFilerLimit {
		t.Fatalf("stored %d filed tasks, want %d", got, pastOldFilerLimit)
	}
}

// TestAgentFiledTaskKeyOfAnotherTask: a key not made for the filer, or a
// command other than create-task, is refused before it is stored.
func TestAgentFiledTaskKeyOfAnotherTask(t *testing.T) {
	owner, _ := storetest.Open(t)
	flag := event.Command{Task: 5, Key: store.AgentFiledTaskKey("set_flag", 5, "a"), Name: event.CommandSetFlag,
		Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}
	for name, c := range map[string]event.Command{"other filer": filedTask(55, "a"), "unprefixed": triageTask("gordon", "mcp-create_task-a"),
		"set-flag": flag} {
		if _, _, err := owner.AcceptAgentFiledTask(ctx, c, 5); !errors.Is(err, event.ErrMalformed) {
			t.Errorf("%s: %v, want ErrMalformed", name, err)
		}
	}
}
