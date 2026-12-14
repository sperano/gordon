package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// createTaskKey is webCreate("c1")'s delivery key.
const createTaskKey = "command/project/gordon/web-c1"

// webStatus is what the web role reads of the command under key.
func webStatus(t *testing.T, web *store.Store, key string) store.CommandStatus {
	t.Helper()
	st, ok, err := web.CommandStatus(ctx, key)
	if err != nil || !ok {
		t.Fatalf("CommandStatus(%s) = %+v, %v, %v; want a row", key, st, ok, err)
	}
	return st
}

// storeWebCommand stores c as the web app does and claims it.
func storeWebCommand(t *testing.T, owner, web *store.Store, c event.Command) store.Item {
	t.Helper()
	if _, dup, err := web.AcceptWebCommand(ctx, c, 0); err != nil || dup {
		t.Fatalf("AcceptWebCommand = %v, %v", dup, err)
	}
	return claimOne(t, owner, "w")
}

// TestWebRoleReadsACommandsStatus: the web role reads how far a command
// it stored got: pending, done with the verdict of a command that did
// nothing (or none), or dead-lettered with why; no row for a key never
// stored.
func TestWebRoleReadsACommandsStatus(t *testing.T) {
	owner, web, _ := webStore(t)
	const key = "command/task/101/web-k"
	it := storeWebCommand(t, owner, web, webCommand(event.CommandClose, "k"))
	if st := webStatus(t, web, key); st != (store.CommandStatus{State: store.InboxPending}) {
		t.Fatalf("stored: %+v, want pending", st)
	}
	if _, err := owner.CompleteWith(ctx, it.Lease, route.Decision{Outcome: route.Ignore, Reason: "task-done"},
		store.Transcript{Verdict: "refused task-done"}); err != nil {
		t.Fatal(err)
	}
	if st := webStatus(t, web, key); st != (store.CommandStatus{State: store.InboxDone, Note: "refused task-done"}) {
		t.Fatalf("refused: %+v", st)
	}
	it = storeWebCommand(t, owner, web, webCommand(event.CommandCancel, "dl"))
	if err := owner.Fail(ctx, it.Lease, "state-unavailable: down"); err != nil {
		t.Fatal(err)
	}
	if st := webStatus(t, web, "command/task/101/web-dl"); st != (store.CommandStatus{State: store.InboxFailed,
		Note: "state-unavailable: down"}) {
		t.Fatalf("dead-lettered: %+v", st)
	}
	if st, ok, err := web.CommandStatus(ctx, "command/task/101/web-none"); err != nil || ok {
		t.Fatalf("no such command: %+v, %v, %v", st, ok, err)
	}
}

// createDecision acts on a create-task with its action.
func createDecision() route.Decision {
	a := action.New(action.CreateTask, action.VikunjaProject(7), "web-c1")
	return route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Project: "gordon",
		Outcome: route.Act, Actions: []action.Action{a}}}}
}

// TestCreateTaskActionNotesItsCommand: a create-task's action, once done
// or dead-lettered, notes its command's inbox row, which the web role
// reads: the form says the task was created, or why it was not.
func TestCreateTaskActionNotesItsCommand(t *testing.T) {
	cases := map[string]struct {
		finish func(s *store.Store, l store.Lease) error
		want   string
	}{
		"created": {func(s *store.Store, l store.Lease) error { return s.ActionDone(ctx, l) }, store.NoteCreated},
		"failed": {func(s *store.Store, l store.Lease) error { return s.ActionFailed(ctx, l, "no Vikunja user") },
			"failed no Vikunja user"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			owner, web, _ := webStore(t)
			it := storeWebCommand(t, owner, web, webCreate("c1"))
			if _, err := owner.Complete(ctx, it.Lease, createDecision()); err != nil {
				t.Fatal(err)
			}
			if st := webStatus(t, web, createTaskKey); st != (store.CommandStatus{State: store.InboxDone}) {
				t.Fatalf("decided: %+v, want done without a note", st)
			}
			if err := c.finish(owner, claimAction(t, owner, "w").Lease); err != nil {
				t.Fatal(err)
			}
			if st := webStatus(t, web, createTaskKey); st != (store.CommandStatus{State: store.InboxDone, Note: c.want}) {
				t.Fatalf("finished: %+v, want the note %q", st, c.want)
			}
		})
	}
}

// cancelBuildKey is the delivery key of the cancel-build web-cb.
const cancelBuildKey = "command/global/web-cb"

// TestCancelBuildActionNotesItsCommand: a cancel-build's action, once
// done or dead-lettered, notes its command's inbox row, which the web
// role reads: the Builds page says the build was cancelled, or why not.
func TestCancelBuildActionNotesItsCommand(t *testing.T) {
	cases := map[string]struct {
		finish func(s *store.Store, l store.Lease) error
		want   string
	}{
		"made": {func(s *store.Store, l store.Lease) error { return s.ActionDone(ctx, l) }, store.NoteCreated},
		"failed": {func(s *store.Store, l store.Lease) error { return s.ActionFailed(ctx, l, "stop failed") },
			"failed stop failed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			owner, web, _ := webStore(t)
			cmd := event.Command{Key: "web-cb", Name: event.CommandCancelBuild, Build: "b-1"}
			it := storeWebCommand(t, owner, web, cmd)
			d := route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act,
				Actions: []action.Action{action.CancelBuild("app", "prod", "b-1", "eric", "web-cb")}}}}
			if _, err := owner.Complete(ctx, it.Lease, d); err != nil {
				t.Fatal(err)
			}
			if st := webStatus(t, web, cancelBuildKey); st != (store.CommandStatus{State: store.InboxDone}) {
				t.Fatalf("decided: %+v, want done without a note", st)
			}
			if err := c.finish(owner, claimAction(t, owner, "w").Lease); err != nil {
				t.Fatal(err)
			}
			if st := webStatus(t, web, cancelBuildKey); st != (store.CommandStatus{State: store.InboxDone, Note: c.want}) {
				t.Fatalf("finished: %+v, want the note %q", st, c.want)
			}
		})
	}
}

// TestOtherActionsNoteNothing: only a create-task's or a
// cancel-build's action notes its row; another's finish leaves the row's note alone, and a finish under
// a lost lease is refused as before.
func TestOtherActionsNoteNothing(t *testing.T) {
	s, dbURL := queued(t)
	a := claimAction(t, s, "w")
	if err := s.ActionDone(ctx, a.Lease); err != nil {
		t.Fatal(err)
	}
	b := claimAction(t, s, "w")
	if err := s.ActionFailed(ctx, b.Lease, "boom"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM inbox WHERE last_error <> ''`); n != 0 {
		t.Fatalf("%d inbox rows noted, want none", n)
	}
	if err := s.ActionDone(ctx, a.Lease); err != store.ErrLeaseLost {
		t.Fatalf("ActionDone again = %v, want ErrLeaseLost", err)
	}
	if err := s.ActionFailed(ctx, b.Lease, "boom"); err != store.ErrLeaseLost {
		t.Fatalf("ActionFailed again = %v, want ErrLeaseLost", err)
	}
}

// TestWebRoleReadsOnlyItsOwnCommands: the web role reads no other row's
// status, not even under a web-looking key: a webhook's, a command a
// worker queued (synthetic) or an agent's.
func TestWebRoleReadsOnlyItsOwnCommands(t *testing.T) {
	owner, web, _ := webStore(t)
	others := map[string]map[string]string{
		"command/task/101/web-synthetic": {event.WebCommandHeader: "1", store.SyntheticHeader: "start"},
		"command/task/101/web-agent":     {event.WebCommandHeader: "1", event.AgentCommandHeader: "mcp"},
		"command/task/101/web-unmarked":  {"X-Test": "1"},
	}
	for key, headers := range others {
		d := delivery(key)
		d.Source, d.Headers = event.SourceCommand, headers
		if _, _, err := owner.Accept(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	accept(t, owner, "vikunja-hook")
	for _, key := range []string{"command/task/101/web-synthetic", "command/task/101/web-agent",
		"command/task/101/web-unmarked", "vikunja-hook"} {
		if st, ok, err := web.CommandStatus(ctx, key); err != nil || ok {
			t.Errorf("CommandStatus(%s) = %+v, %v, %v; want no row", key, st, ok, err)
		}
	}
	storeWebCommand(t, owner, web, webCommand(event.CommandClose, "own"))
	if st := webStatus(t, web, "command/task/101/web-own"); st != (store.CommandStatus{State: store.InboxPending}) {
		t.Fatalf("own command: %+v, want pending", st)
	}
}
