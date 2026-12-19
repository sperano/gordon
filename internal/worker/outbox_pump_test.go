package worker

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// pumpTimeout bounds a wait for an executor's signal: a failure guard,
// never a synchronization.
const pumpTimeout = 10 * time.Second

// pumpTask is the task key of the commands queuing the pump tests'
// actions.
const pumpTask = 2080

// turn is an executor standing for an agent's turn: it signals started,
// then holds its action until finish is closed.
type turn struct {
	started chan struct{}
	finish  chan struct{}
}

func newTurn() *turn { return &turn{started: make(chan struct{}, 1), finish: make(chan struct{})} }

func (e *turn) Execute(context.Context, action.Action) error {
	e.started <- struct{}{}
	<-e.finish
	return nil
}

func (e *turn) Recover(context.Context, action.Action) (bool, error) { return false, nil }

// quick is an executor making its write at once and signalling it.
type quick struct{ made chan string }

func (e *quick) Execute(_ context.Context, a action.Action) error {
	e.made <- a.Key
	return nil
}

func (e *quick) Recover(context.Context, action.Action) (bool, error) { return false, nil }

// pumpOutbox is an outbox of concurrency over e's store: chat-session
// actions are turns, move-task ones quick.
func pumpOutbox(e *env, concurrency int, slow *turn, fast *quick) *Outbox {
	return &Outbox{Store: e.store, Owner: "test-outbox", Concurrency: concurrency, LeaseTTL: testTTL,
		Executors:   map[action.Kind]Executor{action.ChatSession: slow, action.MoveTask: fast},
		MaxAttempts: testMaxAttempts, Backoff: testBackoff, Providers: &Limiter{}, Projects: &Limiter{},
		DeferDelay: time.Second, NoExecutorDelay: time.Minute, Metrics: e.metric, Log: logging.New(e.logs, slog.LevelDebug)}
}

// queueAction decides an agent command (request id) on pumpTask with an
// act queuing a, as the worker decides one.
func queueAction(t *testing.T, e *env, id string, a action.Action) {
	t.Helper()
	c := event.Command{Key: event.AgentKeyPrefix + "move_task-" + id, Task: pumpTask, Name: event.CommandMove,
		Project: "dummy"}
	if _, dup, err := e.store.AcceptAgentCommand(ctx, c); err != nil || dup {
		t.Fatalf("AcceptAgentCommand = %v, %v", dup, err)
	}
	items, err := e.store.Claim(ctx, "test-worker", 1, testTTL)
	if err != nil || len(items) != 1 {
		t.Fatalf("Claim = %d, %v; want 1", len(items), err)
	}
	dec := route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act,
		Actions: []action.Action{a}}}}
	if _, err := e.store.Complete(ctx, items[0].Lease, dec); err != nil {
		t.Fatal(err)
	}
}

func (e *env) actionState(t *testing.T, key string) string {
	t.Helper()
	var state string
	storetest.QueryRow(t, e.dbURL, `SELECT state FROM actions WHERE key = $1`, []any{key}, &state)
	return state
}

func pump(t *testing.T, o *Outbox, c context.Context) int {
	t.Helper()
	n, err := o.Pump(c, ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(pumpTimeout):
		t.Fatalf("%s: nothing within %s", what, pumpTimeout)
	}
	var zero T
	return zero
}

var (
	chatTurn = action.New(action.ChatSession, action.KelosSession("kelos-agents", "global-chat"), "turn")
	moveIt   = action.New(action.MoveTask, action.Task(pumpTask), "dummy")
)

// TestPumpMakesAWriteQueuedDuringALongAction: a move the global chat's
// turn queues while that turn is still running is made at once, the
// turn's action still running: the outbox no longer waits for a
// batch's every action before claiming the next.
func TestPumpMakesAWriteQueuedDuringALongAction(t *testing.T) {
	e := newBareEnv(t)
	slow, fast := newTurn(), &quick{made: make(chan string, 1)}
	o := pumpOutbox(e, testConcurrency, slow, fast)
	queueAction(t, e, "turn", chatTurn)
	if n := pump(t, o, ctx); n != 1 {
		t.Fatalf("first pump claimed %d, want the turn", n)
	}
	waitFor(t, slow.started, "turn")
	queueAction(t, e, "move", moveIt)
	if n := pump(t, o, ctx); n != 1 {
		t.Fatalf("second pump claimed %d, want the move", n)
	}
	if got := waitFor(t, fast.made, "move"); got != moveIt.Key {
		t.Fatalf("made %s, want the move", got)
	}
	close(slow.finish)
	o.Wait()
	if move, chat := e.actionState(t, moveIt.Key), e.actionState(t, chatTurn.Key); move != store.ActionDone ||
		chat != store.ActionDone {
		t.Fatalf("move %s, turn %s; want both done", move, chat)
	}
}

// TestPumpWithEverySlotTakenClaimsNothingOnceStopped: with every slot
// held by a running action, a pump whose context ended returns without
// claiming the action queued behind it, which stays pending.
func TestPumpWithEverySlotTakenClaimsNothingOnceStopped(t *testing.T) {
	e := newBareEnv(t)
	slow, fast := newTurn(), &quick{made: make(chan string, 1)}
	o := pumpOutbox(e, 1, slow, fast)
	queueAction(t, e, "turn", chatTurn)
	pump(t, o, ctx)
	waitFor(t, slow.started, "turn")
	queueAction(t, e, "move", moveIt)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if n := pump(t, o, stopped); n != 0 {
		t.Fatalf("pump claimed %d, want none", n)
	}
	if st := e.actionState(t, moveIt.Key); st != store.ActionPending {
		t.Fatalf("move %s, want pending", st)
	}
	close(slow.finish)
	o.Wait()
	if n := pump(t, o, ctx); n != 1 {
		t.Fatalf("pump after the turn claimed %d, want the move", n)
	}
	o.Wait()
	if got := waitFor(t, fast.made, "move"); got != moveIt.Key {
		t.Fatalf("made %s, want the move", got)
	}
}

// TestPumpWithEverySlotTakenWaitsForOne: with Concurrency's only slot
// held by a running turn, a pump with a live context does not return
// until the turn ends, then claims the one action queued behind it.
func TestPumpWithEverySlotTakenWaitsForOne(t *testing.T) {
	e := newBareEnv(t)
	slow, fast := newTurn(), &quick{made: make(chan string, 1)}
	o := pumpOutbox(e, 1, slow, fast)
	queueAction(t, e, "turn", chatTurn)
	pump(t, o, ctx)
	waitFor(t, slow.started, "turn")
	queueAction(t, e, "move", moveIt)
	claimed := make(chan int, 1)
	go func() {
		n, err := o.Pump(ctx, ctx)
		if err != nil {
			t.Error(err)
		}
		claimed <- n
	}()
	select {
	case n := <-claimed:
		t.Fatalf("pump returned %d with the slot held", n)
	default:
	}
	if st := e.actionState(t, moveIt.Key); st != store.ActionPending {
		t.Fatalf("move %s with the slot held, want pending", st)
	}
	close(slow.finish)
	if n := waitFor(t, claimed, "pump"); n != 1 {
		t.Fatalf("pump claimed %d once the slot freed, want the move", n)
	}
	if got := waitFor(t, fast.made, "move"); got != moveIt.Key {
		t.Fatalf("made %s, want the move", got)
	}
	o.Wait()
}

// TestTickWaitsForWhatItStarted: Tick, one step, returns only once the
// actions it claimed are done.
func TestTickWaitsForWhatItStarted(t *testing.T) {
	e := newBareEnv(t)
	fast := &quick{made: make(chan string, 1)}
	o := pumpOutbox(e, testConcurrency, newTurn(), fast)
	queueAction(t, e, "move", moveIt)
	if n := perform(t, o); n != 1 {
		t.Fatalf("tick claimed %d, want 1", n)
	}
	if st := e.actionState(t, moveIt.Key); st != store.ActionDone {
		t.Fatalf("move %s after the tick, want done", st)
	}
}
