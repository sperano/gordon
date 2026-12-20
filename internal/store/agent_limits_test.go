package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// oldestAge is how long before now the tests set a limit's oldest row's
// received_at, so the room it frees is at a known time.
const oldestAge = 10 * time.Minute

// TestAgentLimitErrorMessage: the refusal names its budget, limit,
// maximum, window and the UTC time room frees, and is
// ErrAgentCommandLimit.
func TestAgentLimitErrorMessage(t *testing.T) {
	err := &store.AgentLimitError{Budget: store.AskBudget, Limit: store.LimitFiledTasksPerTask,
		Max: store.MaxAskFiledTasksPerTask, FreesAt: time.Date(2026, 12, 20, 15, 4, 5, 0, time.FixedZone("x", 3600))}
	const want = "agent command limit reached: ask limit of 50 filed tasks per task within 1h0m0s, room at 2026-12-20T14:04:05Z"
	if err.Error() != want {
		t.Fatalf("message %q, want %q", err.Error(), want)
	}
	if !errors.Is(err, store.ErrAgentCommandLimit) {
		t.Fatal("an AgentLimitError is no ErrAgentCommandLimit")
	}
	if got := store.RunBudget.String(); got != "agent" {
		t.Fatalf("run budget named %q, want agent", got)
	}
}

// limitErr is err as an *AgentLimitError, failing t when it is none.
func limitErr(t *testing.T, err error) *store.AgentLimitError {
	t.Helper()
	var le *store.AgentLimitError
	if !errors.As(err, &le) {
		t.Fatalf("err = %v, want an AgentLimitError", err)
	}
	return le
}

// ageRow sets the received_at of the row keyed key oldestAge back and
// returns when room frees once it leaves the window, read from the
// database.
func ageRow(t *testing.T, dbURL, key string) time.Time {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var at time.Time
	if err := conn.QueryRow(ctx, `UPDATE inbox SET received_at = now() - make_interval(secs => $2)
		WHERE delivery_key = $1 RETURNING received_at`, key, oldestAge.Seconds()).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at.Add(store.AgentCommandWindow)
}

// wantLimit fails t unless err refuses past limit l of budget b at max,
// room freeing at freesAt.
func wantLimit(t *testing.T, err error, b store.AgentBudget, l store.AgentLimit, max int, freesAt time.Time) {
	t.Helper()
	le := limitErr(t, err)
	if le.Budget != b || le.Limit != l || le.Max != max || !le.FreesAt.Equal(freesAt) {
		t.Fatalf("refusal %+v, want %s %s at %d freeing at %s", le, b, l, max, freesAt)
	}
}

// fileTasks files n tasks of task filer under budget b, request ids
// prefix and 0..n-1, each stored.
func fileTasks(t *testing.T, s *store.Store, filer int64, b store.AgentBudget, prefix string, n int) {
	t.Helper()
	for i := range n {
		c := filedTask(filer, fmt.Sprintf("%s%d", prefix, i))
		if _, dup, err := s.AcceptAgentFiledTask(ctx, c, filer, b); err != nil || dup {
			t.Fatalf("%s = %t, %v; want stored", c.DeliveryKey(), dup, err)
		}
	}
}

// TestAskFiledTasksReachTheirHigherLimit: an ask files up to
// MaxAskFiledTasksPerTask tasks of one task, past the run budget's
// MaxAgentFiledTasksPerTask, and the next is refused naming the ask's
// limit and when its oldest filing leaves the window; the task's runs
// keep their own room, and are refused at their own limit.
func TestAskFiledTasksReachTheirHigherLimit(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	fileTasks(t, owner, 5, store.AskBudget, "ask", store.MaxAskFiledTasksPerTask)
	askFrees := ageRow(t, dbURL, filedTask(5, "ask0").DeliveryKey())
	_, dup, err := owner.AcceptAgentFiledTask(ctx, filedTask(5, "ask-over"), 5, store.AskBudget)
	if dup {
		t.Fatal("ask past its limit answered dup")
	}
	wantLimit(t, err, store.AskBudget, store.LimitFiledTasksPerTask, store.MaxAskFiledTasksPerTask, askFrees)

	fileTasks(t, owner, 5, store.RunBudget, "run", store.MaxAgentFiledTasksPerTask)
	runFrees := ageRow(t, dbURL, filedTask(5, "run0").DeliveryKey())
	_, _, err = owner.AcceptAgentFiledTask(ctx, filedTask(5, "run-over"), 5, store.RunBudget)
	wantLimit(t, err, store.RunBudget, store.LimitFiledTasksPerTask, store.MaxAgentFiledTasksPerTask, runFrees)
	if _, dup, err := owner.AcceptAgentFiledTask(ctx, filedTask(5, "ask0"), 5, store.RunBudget); err != nil || !dup {
		t.Fatalf("repeat past the limit = %t, %v; want a duplicate", dup, err)
	}
}

// TestProjectCommandBudgetsCountApart: the runs' create_task calls fill
// MaxAgentProjectCommands without using up the asks' room, the asks
// then fill MaxAskProjectCommands, and each budget refuses past its own
// maximum while the other's rows are not counted.
func TestProjectCommandBudgetsCountApart(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	runFilers := store.MaxAgentProjectCommands / store.MaxAgentFiledTasksPerTask
	for f := range runFilers {
		fileTasks(t, owner, int64(100+f), store.RunBudget, "run", store.MaxAgentFiledTasksPerTask)
	}
	runFrees := ageRow(t, dbURL, filedTask(100, "run0").DeliveryKey())
	askFilers := store.MaxAskProjectCommands / store.MaxAskFiledTasksPerTask
	for f := range askFilers {
		fileTasks(t, owner, int64(200+f), store.AskBudget, "ask", store.MaxAskFiledTasksPerTask)
	}
	askFrees := ageRow(t, dbURL, filedTask(200, "ask0").DeliveryKey())
	_, _, err := owner.AcceptAgentFiledTask(ctx, filedTask(300, "over"), 300, store.AskBudget)
	wantLimit(t, err, store.AskBudget, store.LimitProjectCommands, store.MaxAskProjectCommands, askFrees)
	_, _, err = owner.AcceptAgentFiledTask(ctx, filedTask(300, "over"), 300, store.RunBudget)
	wantLimit(t, err, store.RunBudget, store.LimitProjectCommands, store.MaxAgentProjectCommands, runFrees)
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key LIKE '%-300-over'`); got != 0 {
		t.Fatalf("refused commands stored %d times", got)
	}
}

// askFlag is an ask's set-flag on task 2080 under request id id.
func askFlag(id string) event.Command {
	c := agentFlag
	c.Key = "mcp-set_flag-" + id
	return c
}

// asksBeforeRuns is how many ask rows TestTaskCommandBudgetsCountApart
// stores before the runs fill their budget.
const asksBeforeRuns = 10

// TestTaskCommandBudgetsCountApart: a task's runs fill
// MaxAgentCommandsPerTask, after asksBeforeRuns ask rows on the task,
// and are refused past it, while the asks on
// the task still store up to MaxAskCommandsPerTask, their owner's
// commands counted with their other writes, and are refused past that;
// a workstation agent's lifecycle command (an ask's row of RunBudget)
// counts with the runs.
func TestTaskCommandBudgetsCountApart(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	storeAsks := func(from, to int) {
		t.Helper()
		for i := from; i < to; i++ {
			if _, dup, err := owner.AcceptAgentCommand(ctx, askFlag(fmt.Sprintf("ask%d", i)), store.AskBudget); err != nil || dup {
				t.Fatalf("ask command %d = %t, %v; want stored", i, dup, err)
			}
		}
	}
	// The ask rows stored first must leave the run budget its whole room.
	storeAsks(0, asksBeforeRuns)
	for i := range store.MaxAgentCommandsPerTask {
		if _, dup, err := owner.AcceptAgentCommand(ctx, askFlag(fmt.Sprintf("run%d", i)), store.RunBudget); err != nil || dup {
			t.Fatalf("run command %d = %t, %v; want stored", i, dup, err)
		}
	}
	runFrees := ageRow(t, dbURL, askFlag("run0").DeliveryKey())
	_, _, err := owner.AcceptAgentCommand(ctx, askFlag("run-over"), store.RunBudget)
	wantLimit(t, err, store.RunBudget, store.LimitCommandsPerTask, store.MaxAgentCommandsPerTask, runFrees)
	_, _, err = owner.AcceptAskOwnerCommand(ctx, askClose, "workstation-claude", store.RunBudget)
	wantLimit(t, err, store.RunBudget, store.LimitCommandsPerTask, store.MaxAgentCommandsPerTask, runFrees)

	storeAsks(asksBeforeRuns, store.MaxAskCommandsPerTask-1)
	if _, dup, err := owner.AcceptAskOwnerCommand(ctx, askClose, "claude-opus", store.AskBudget); err != nil || dup {
		t.Fatalf("ask's owner's command within its limit = %t, %v; want stored", dup, err)
	}
	askFrees := ageRow(t, dbURL, askFlag("ask0").DeliveryKey())
	_, _, err = owner.AcceptAgentCommand(ctx, askFlag("ask-over"), store.AskBudget)
	wantLimit(t, err, store.AskBudget, store.LimitCommandsPerTask, store.MaxAskCommandsPerTask, askFrees)
}

// TestWorkerStoresAskBudgetRows: as the worker role, an ask's write and
// filed task are stored with AskTokenHeader, a run's without it.
func TestWorkerStoresAskBudgetRows(t *testing.T) {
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
	if _, _, err := ws.AcceptAgentCommand(ctx, askFlag("ask"), store.AskBudget); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.AcceptAgentFiledTask(ctx, filedTask(5, "ask"), 5, store.AskBudget); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.AcceptAgentCommand(ctx, askFlag("run"), store.RunBudget); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int{askFlag("ask").DeliveryKey(): 1,
		filedTask(5, "ask").DeliveryKey(): 1, askFlag("run").DeliveryKey(): 0} {
		if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1 AND headers ->> $2 = 'ask'`,
			key, store.AskTokenHeader); got != want {
			t.Errorf("%s: %d rows with the ask header, want %d", key, got, want)
		}
	}
}
