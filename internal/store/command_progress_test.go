package store_test

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// progressReasonLength is the store's cut of a reason it reports
// (maxFailureLength).
const progressReasonLength = 300

// workerRole opens the store as the worker role, which the MCP server's
// reads run as.
func workerRole(t *testing.T) (owner, worker *store.Store) {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	name := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: name}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	return owner, ws
}

func agentMove(id string) event.Command {
	return event.Command{Key: "mcp-move_task-" + id, Task: 2080, Name: event.CommandMove, Project: "dummy"}
}

func progress(t *testing.T, ws *store.Store, keys ...string) store.CommandProgress {
	t.Helper()
	p, ok, err := ws.CommandProgress(ctx, keys)
	if err != nil || !ok {
		t.Fatalf("CommandProgress(%v) = %+v, %v, %v; want a row", keys, p, ok, err)
	}
	return p
}

// TestCommandProgressFollowsTheActions: the worker role reads an agent
// command pending, then decided with its actions open, still open while
// claimed, then with the ones Gordon gave up on (dead-lettered,
// cancelled) counted failed and
// the first one's reason, cut; the first stored of the keys asked
// answers, and a key never stored is no row.
func TestCommandProgressFollowsTheActions(t *testing.T) {
	owner, ws := workerRole(t)
	const key = "command/task/2080/mcp-move_task-m1"
	if _, _, err := ws.AcceptAgentCommand(ctx, agentMove("m1"), store.RunBudget); err != nil {
		t.Fatal(err)
	}
	ask := "command/task/2080/mcp-ask-move_task-m1"
	if p := progress(t, ws, ask, key); p != (store.CommandProgress{DeliveryKey: key,
		CommandStatus: store.CommandStatus{State: store.InboxPending}}) {
		t.Fatalf("stored: %+v", p)
	}
	made := action.New(action.MoveTask, action.Task(2080), "dummy")
	dead := action.New(action.AddLabel, action.Task(2080), "a")
	cancelled := action.New(action.AddLabel, action.Task(2080), "b")
	it := claimOne(t, owner, "w")
	if _, err := owner.Complete(ctx, it.Lease, route.Decision{Families: []route.FamilyDecision{{
		Family: run.TaskCommand, Outcome: route.Act, Actions: []action.Action{made, dead, cancelled}}}}); err != nil {
		t.Fatal(err)
	}
	if p := progress(t, ws, key); p.State != store.InboxDone || p.Note != "" || p.OpenActions != 3 ||
		p.FailedActions != 0 || p.Failure != "" {
		t.Fatalf("decided: %+v, want done with 3 open actions", p)
	}
	claimed, err := owner.ClaimActions(ctx, "w", 3, testTTL)
	if err != nil || len(claimed) != 3 {
		t.Fatalf("ClaimActions = %d, %v", len(claimed), err)
	}
	if p := progress(t, ws, key); p.OpenActions != 3 || p.FailedActions != 0 {
		t.Fatalf("running: %+v, want 3 open actions while claimed", p)
	}
	long := strings.Repeat("x", progressReasonLength+1)
	for _, c := range claimed {
		switch c.Action.Key {
		case made.Key:
			err = owner.ActionDone(ctx, c.Lease)
		case dead.Key:
			err = owner.ActionFailed(ctx, c.Lease, long)
		default:
			err = owner.ActionCancelled(ctx, c.Lease, "run stopped")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if p := progress(t, ws, key); p.OpenActions != 0 || p.FailedActions != 2 ||
		p.Failure != long[:progressReasonLength] {
		t.Fatalf("finished: %+v, want 2 failed, the dead letter's reason cut", p)
	}
	if p, ok, err := ws.CommandProgress(ctx, []string{ask}); err != nil || ok {
		t.Fatalf("never stored: %+v, %v, %v; want no row", p, ok, err)
	}
}

// TestCommandProgressNotesTheRow: a command refused reads its verdict;
// one dead-lettered reads failed, its reason cut.
func TestCommandProgressNotesTheRow(t *testing.T) {
	owner, ws := workerRole(t)
	if _, _, err := ws.AcceptAgentCommand(ctx, agentMove("r"), store.RunBudget); err != nil {
		t.Fatal(err)
	}
	it := claimOne(t, owner, "w")
	if _, err := owner.CompleteWith(ctx, it.Lease, route.Decision{Families: []route.FamilyDecision{{
		Family: run.TaskCommand, Outcome: route.Ignore, Reason: "pr-open"}}},
		store.Transcript{Verdict: "refused pr-open"}); err != nil {
		t.Fatal(err)
	}
	if p := progress(t, ws, "command/task/2080/mcp-move_task-r"); p.State != store.InboxDone ||
		p.Note != "refused pr-open" || p.OpenActions != 0 || p.FailedActions != 0 {
		t.Fatalf("refused: %+v", p)
	}
	if _, _, err := ws.AcceptAgentCommand(ctx, agentMove("f"), store.RunBudget); err != nil {
		t.Fatal(err)
	}
	it = claimOne(t, owner, "w")
	long := strings.Repeat("y", progressReasonLength+1)
	if err := owner.Fail(ctx, it.Lease, long); err != nil {
		t.Fatal(err)
	}
	if p := progress(t, ws, "command/task/2080/mcp-move_task-f"); p.State != store.InboxFailed ||
		p.Note != long[:progressReasonLength] {
		t.Fatalf("dead-lettered: %+v", p)
	}
}

// TestCommandProgressAnswersTheFirstStored: with a row stored under each
// key asked, the one stored first (the lower inbox id) answers, whatever
// order the keys are asked in. The first stored key sorts after the
// second, so picking the smallest key would answer wrong.
func TestCommandProgressAnswersTheFirstStored(t *testing.T) {
	_, ws := workerRole(t)
	const (
		first  = "command/task/2080/mcp-move_task-o"
		second = "command/task/2080/mcp-ask-close_task-r1"
	)
	if _, _, err := ws.AcceptAgentCommand(ctx, agentMove("o"), store.RunBudget); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.AcceptAskOwnerCommand(ctx, askClose, "claude-opus", store.AskBudget); err != nil {
		t.Fatal(err)
	}
	for _, keys := range [][]string{{second, first}, {first, second}} {
		if p := progress(t, ws, keys...); p.DeliveryKey != first {
			t.Fatalf("CommandProgress(%v) answered %q, want the first stored %q", keys, p.DeliveryKey, first)
		}
	}
	if p := progress(t, ws, second); p.DeliveryKey != second {
		t.Fatalf("CommandProgress(%q) answered %q", second, p.DeliveryKey)
	}
}
