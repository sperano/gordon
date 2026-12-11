package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// workstationLimit is the workstation limit TestWorkstationCommandLimit
// sets.
const workstationLimit = 2

// workstationFlag is agentFlag on task, keyed key.
func workstationFlag(task int64, key string) event.Command {
	c := agentFlag
	c.Task, c.Key = task, key
	return c
}

// TestWorkstationCommandLimit: the workstation's commands count toward
// its limit across tasks (an older one, a task token's command and an
// owner's row with a workstation-like key do not); past it a new
// workstation command is refused with ErrAgentCommandLimit and not
// stored, on a task of its own limit too, while a repeated key still
// answers dup and a task token's command is still stored.
func TestWorkstationCommandLimit(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, _, err := owner.Accept(ctx, store.Delivery{Source: event.SourceCommand,
		DeliveryKey: "command/task/2082/mcp-ws-set_flag-owner", RequestKey: "command/task/2082/mcp-ws-set_flag-owner",
		Kind: event.CommandTask, Headers: map[string]string{}, Body: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []event.Command{workstationFlag(2080, "mcp-ws-set_flag-old"),
		workstationFlag(2082, "mcp-set_flag-token")} {
		if _, dup, err := owner.AcceptWorkstationCommandWithin(ctx, c, workstationLimit); err != nil || dup {
			t.Fatalf("%s = %t, %v", c.DeliveryKey(), dup, err)
		}
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE inbox SET received_at = now() - make_interval(secs => $1)
		WHERE delivery_key = 'command/task/2080/mcp-ws-set_flag-old'`, (store.AgentCommandWindow + time.Minute).Seconds()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []event.Command{workstationFlag(2080, "mcp-ws-set_flag-a"), workstationFlag(2081, "mcp-ws-set_flag-b")} {
		if _, dup, err := owner.AcceptWorkstationCommandWithin(ctx, c, workstationLimit); err != nil || dup {
			t.Fatalf("%s within the limit = %t, %v; want stored", c.DeliveryKey(), dup, err)
		}
	}
	key, dup, err := owner.AcceptWorkstationCommandWithin(ctx, workstationFlag(2082, "mcp-ws-set_flag-c"), workstationLimit)
	if !errors.Is(err, store.ErrAgentCommandLimit) || dup || key != "command/task/2082/mcp-ws-set_flag-c" {
		t.Fatalf("past the limit = %q, %t, %v; want ErrAgentCommandLimit", key, dup, err)
	}
	if _, dup, err := owner.AcceptWorkstationCommandWithin(ctx, workstationFlag(2080, "mcp-ws-set_flag-a"), workstationLimit); err != nil || !dup {
		t.Fatalf("repeat past the limit = %t, %v; want a duplicate", dup, err)
	}
	if _, dup, err := owner.AcceptWorkstationCommandWithin(ctx, workstationFlag(2082, "mcp-set_flag-token2"), workstationLimit); err != nil || dup {
		t.Fatalf("task token's command past the workstation limit = %t, %v; want stored", dup, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = 'command/task/2082/mcp-ws-set_flag-c'`); got != 0 {
		t.Fatalf("refused command stored %d times", got)
	}
}

// TestWorkstationCommandDefaultLimit: AcceptAgentCommand counts a
// workstation command against MaxWorkstationCommands across tasks: with
// that many stored on distinct tasks, the next is refused.
func TestWorkstationCommandDefaultLimit(t *testing.T) {
	owner, _ := storetest.Open(t)
	for i := range store.MaxWorkstationCommands {
		c := workstationFlag(int64(3000+i), "mcp-ws-set_flag-d")
		if _, dup, err := owner.AcceptAgentCommand(ctx, c); err != nil || dup {
			t.Fatalf("%s within the limit = %t, %v; want stored", c.DeliveryKey(), dup, err)
		}
	}
	_, _, err := owner.AcceptAgentCommand(ctx, workstationFlag(4000, "mcp-ws-set_flag-d"))
	if !errors.Is(err, store.ErrAgentCommandLimit) {
		t.Fatalf("past the limit: %v; want ErrAgentCommandLimit", err)
	}
}
