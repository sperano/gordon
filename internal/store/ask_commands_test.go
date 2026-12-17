package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// askClose is an ask's close of task 2080, for the owner.
var askClose = event.Command{Key: "mcp-ask-close_task-r1", Task: 2080, Name: event.CommandClose}

// askHeaders are an ask's row's headers, its agent claude-opus.
var askHeaders = map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: "claude-opus"}

// TestAskOwnerCommandDelivery: an ask's owner's command is an agent's
// command row marked as the ask's, which the router parses back with
// the ask's agent; anything else is refused before it is stored.
func TestAskOwnerCommandDelivery(t *testing.T) {
	d, err := store.AskOwnerCommand(askClose, "claude-opus")
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != event.SourceCommand || d.DeliveryKey != "command/task/2080/mcp-ask-close_task-r1" ||
		d.RequestKey != d.DeliveryKey || d.Kind != event.CommandTask || !reflect.DeepEqual(d.Headers, askHeaders) {
		t.Fatalf("delivery %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(ev.Command, &askClose) || ev.Ask != "claude-opus" {
		t.Fatalf("parsed %+v by %q, %v; want the command back by claude-opus", ev.Command, ev.Ask, err)
	}
	for _, c := range []struct {
		name  string
		cmd   event.Command
		agent string
		want  string
	}{
		{"an agent's command", event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandSetFlag,
			Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}, "claude-opus",
			"set-flag is no owner's command an ask sends"},
		{"the owner's go naming no proposal", event.Command{Key: "mcp-ask-t-r1", Task: 2080,
			Name: event.CommandApproveSubtasks}, "claude-opus", "approve-subtasks names the proposals it decides"},
		{"an agent's key", event.Command{Key: "mcp-close-r1", Task: 2080, Name: event.CommandClose}, "claude-opus",
			"an ask's command key starts mcp-ask-"},
		{"no agent name", askClose, "claude opus", `ask agent "claude opus" is no agent name`},
		{"no agent", askClose, "", `ask agent "" is no agent name`},
		{"a note without text", event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandNote},
			"claude-opus", "text is required"},
		{"a chain step", event.Command{Key: "mcp-ask-t-r1", Task: 2080, Name: event.CommandStart, Chain: 9},
			"claude-opus", "only Gordon's own commands take a chain"},
	} {
		if _, err := store.AskOwnerCommand(c.cmd, c.agent); !errors.Is(err, event.ErrMalformed) ||
			!strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// TestWorkerAcceptsAskOwnerCommands: the worker role stores an ask's
// owner's command once by its key, with the ask's agent.
func TestWorkerAcceptsAskOwnerCommands(t *testing.T) {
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
	key, dup, err := ws.AcceptAskOwnerCommand(ctx, askClose, "claude-opus")
	if err != nil || dup || key != "command/task/2080/mcp-ask-close_task-r1" {
		t.Fatalf("first = %q, %t, %v", key, dup, err)
	}
	if _, dup, err := ws.AcceptAskOwnerCommand(ctx, askClose, "claude-opus"); err != nil || !dup {
		t.Fatalf("again = %t, %v; want a duplicate", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1 AND headers ->> $2 = 'claude-opus'`,
		key, event.AskCommandHeader); got != 1 {
		t.Fatalf("%d ask rows stored, want 1", got)
	}
}

// TestGrantWorkerInsertPolicyAdmitsAskRowsOnly: as the worker role, the
// inbox insert policy admits an owner's command on an ask's row (both
// headers, an ask's key) and refuses the same command on a run's row
// (the agent header alone), under an agent's key with the ask header, or
// without the agent header; a run's go on proposals, under an agent's or
// an ask's key; and on an ask's row an agent's command, a do, a chain
// step, or Gordon's own header; and a set-mode, the owner's web command
// alone, on an ask's row or a run's.
func TestGrantWorkerInsertPolicyAdmitsAskRowsOnly(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, storetest.WithUser(t, dbURL, worker, rolePassword))
	agent := map[string]string{event.AgentCommandHeader: "mcp"}
	askOnly := map[string]string{event.AskCommandHeader: "claude-opus"}
	synthetic := map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: "claude-opus",
		store.SyntheticHeader: "start"}
	closeCmd := event.Command{Task: 5, Name: event.CommandClose}
	flag := agentFlag
	flag.Task = 5
	for _, r := range []struct {
		name, key string
		row       agentRow
	}{
		{"a run's close", "mcp-close-r1", agentRow{agent, closeCmd}},
		{"a run's close under an ask's key", "mcp-ask-close-r2", agentRow{agent, closeCmd}},
		{"an ask's close under an agent's key", "mcp-close-r3", agentRow{askHeaders, closeCmd}},
		{"an ask's close without the agent header", "mcp-ask-close-r4", agentRow{askOnly, closeCmd}},
		{"an ask's set-flag", "mcp-ask-flag-r5", agentRow{askHeaders, flag}},
		{"a run's approve", "mcp-approve-r6", agentRow{agent,
			event.Command{Task: 5, Name: event.CommandApproveSubtasks, Proposals: []int64{1}}}},
		{"a run's reject under an ask's key", "mcp-ask-reject-r6", agentRow{agent,
			event.Command{Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{1}}}},
		{"an ask's ask", "mcp-ask-ask-r7", agentRow{askHeaders, event.Command{Task: 5, Name: event.CommandAsk, Text: "why?"}}},
		{"a run's do", "mcp-do-r7", agentRow{agent, event.Command{Task: 5, Name: event.CommandDo, Text: "go"}}},
		{"a run's plan under an ask's key", "mcp-ask-plan-r7", agentRow{agent,
			event.Command{Task: 5, Name: event.CommandPlan, Text: "go"}}},
		{"an ask's chain step", "mcp-ask-start-r8", agentRow{askHeaders,
			event.Command{Task: 5, Name: event.CommandStart, Chain: 9}}},
		{"a synthetic ask's close", "mcp-ask-close-r9", agentRow{synthetic, closeCmd}},
		{"an ask's set-mode", "mcp-ask-set-mode-r10", agentRow{askHeaders,
			event.Command{Task: 5, Name: event.CommandSetMode, Mode: event.SetModeOps, OpsTarget: "cluster"}}},
		{"a run's set-mode", "mcp-set-mode-r11", agentRow{agent,
			event.Command{Task: 5, Name: event.CommandSetMode, Mode: event.SetModeOps, OpsTarget: "cluster"}}},
	} {
		if err := insertCommandRow(conn, r.key, r.row); !denied(err) {
			t.Errorf("worker insert of %s = %v, want permission denied", r.name, err)
		}
	}
	for i, name := range event.AskOwnerCommands {
		c := event.Command{Task: 5, Name: name}
		if err := insertCommandRow(conn, fmt.Sprintf("mcp-ask-t-ok%d", i), agentRow{askHeaders, c}); err != nil {
			t.Errorf("worker insert of an ask's %s = %v, want it stored", name, err)
		}
	}
}

// TestAskOwnerCommandsShareTheAgentLimit: an ask's owner's commands count
// toward the task's agent command limit with its agents' writes.
func TestAskOwnerCommandsShareTheAgentLimit(t *testing.T) {
	owner, _ := storetest.Open(t)
	for i := range store.MaxAgentCommandsPerTask {
		c := agentFlag
		c.Key = fmt.Sprintf("mcp-set_flag-n%d", i)
		if _, dup, err := owner.AcceptAgentCommand(ctx, c); err != nil || dup {
			t.Fatalf("%s = %t, %v", c.Key, dup, err)
		}
	}
	key, dup, err := owner.AcceptAskOwnerCommand(ctx, askClose, "claude-opus")
	if !errors.Is(err, store.ErrAgentCommandLimit) || dup || key != "command/task/2080/mcp-ask-close_task-r1" {
		t.Fatalf("past the limit = %q, %t, %v; want ErrAgentCommandLimit", key, dup, err)
	}
	if _, _, err := owner.AcceptAskOwnerCommand(ctx, event.Command{Key: "mcp-close-r1", Task: 2080,
		Name: event.CommandClose}, "claude-opus"); !errors.Is(err, event.ErrMalformed) {
		t.Fatalf("an agent's key = %v, want ErrMalformed", err)
	}
}

// TestTaskArchivedByID: the worker reads a task's archive mark by its
// Gordon id; a missing task is ErrNoTask.
func TestTaskArchivedByID(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, err := owner.SeedTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog),
		taskRow(102, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	open, archived := gordonID(t, owner, 101), gordonID(t, owner, 102)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, archived)
	ws := workerStore(t, owner, dbURL)
	for id, want := range map[int64]bool{open: false, archived: true} {
		if got, err := ws.TaskArchivedByID(ctx, id); err != nil || got != want {
			t.Errorf("task %d: %v, %v; want %v", id, got, err, want)
		}
	}
	if _, err := ws.TaskArchivedByID(ctx, 999999); !errors.Is(err, store.ErrNoTask) {
		t.Errorf("missing task: %v, want ErrNoTask", err)
	}
}
