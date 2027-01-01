package lifecycle

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// filedRequest and filedTitle are the request id and the title of the
// held task's agent's create_task.
const (
	filedRequest = "follow-up"
	filedTitle   = "After the fix"
)

// fileTask has the held task's agent file a create-task in project
// gordon, standing to the held task as kind says, decides it and
// performs its actions (the creation with its relation); it answers the
// created task's Gordon id.
func (w *heldWorld) fileTask(t *testing.T, kind event.RelationKind) int64 {
	t.Helper()
	routing := w.proc.State.Config
	w.out.Executors[action.CreateTask] = &Executor{Policy: routing.Policy, Agents: []string{"claude-opus"},
		Runs: w.store, Lock: w.store, Thread: w.thread(routing), Namespace: route.KelosNamespace,
		Gordon: w.store, Tasks: w.store, Starts: w.store}
	c := event.Command{Key: store.AgentFiledTaskKey("create_task", heldID, filedRequest),
		Name: event.CommandCreateTask, Project: "gordon", NewTask: &event.CommandNewTask{Title: filedTitle,
			Mode: event.NewTaskDo, Agent: "claude-opus",
			Relations: []event.CommandRelation{{Kind: kind, Other: heldID}}}}
	if _, _, err := w.store.AcceptAgentFiledTask(ctx, c, heldID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.proc.Tick(ctx, ctx); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	var id int64
	storetest.QueryRow(t, w.dbURL, `SELECT id FROM tasks WHERE title = $1`, []any{filedTitle}, &id)
	return id
}

// start stores and decides the owner's start of task id, and performs
// its actions.
func (w *heldWorld) start(t *testing.T, id int64) {
	t.Helper()
	body, err := json.Marshal(event.Command{Key: "start-filed", Task: id, Name: event.CommandStart})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.store.Accept(ctx, store.Delivery{Source: event.SourceCommand, DeliveryKey: ev.DeliveryKey,
		RequestKey: ev.RequestKey, Kind: ev.Kind, Scope: ev.Scope(), Headers: map[string]string{}, Body: body}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.proc.Tick(ctx, ctx); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
}

// startOutcome is the status of task id and the world's submit-task
// actions: the held task itself is never started here.
func (w *heldWorld) startOutcome(t *testing.T, id int64) (status string, submits int) {
	t.Helper()
	storetest.QueryRow(t, w.dbURL, `SELECT status FROM tasks WHERE id = $1`, []any{id}, &status)
	storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM actions WHERE kind = 'submit-task'`, nil, &submits)
	return status, submits
}

// TestFiledTaskBlockedByItsFilerWaits: a task an agent files blocked_by
// its own task is created with that relation, so the owner's start while
// the filer is open queues it and submits no run; a task filed related
// to, or blocking, its filer is started at once (its submission waits for
// the variant's slot only).
func TestFiledTaskBlockedByItsFilerWaits(t *testing.T) {
	cases := []struct {
		kind event.RelationKind
		// stored is the relation task_relations holds; filerFirst, that
		// it goes from the filer to the new task.
		stored     store.RelationKind
		filerFirst bool
		status     store.TaskStatus
		submits    int
	}{
		{event.RelationBlockedBy, store.RelationBlockedBy, false, store.StatusQueued, 0},
		{event.RelationBlocking, store.RelationBlockedBy, true, store.StatusRunning, 1},
		{event.RelationRelated, store.RelationRelated, true, store.StatusRunning, 1},
	}
	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			w := newHeldWorld(t)
			id := w.fileTask(t, c.kind)
			from, to := id, int64(heldID)
			if c.filerFirst {
				from, to = to, from
			}
			var rels int
			storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM task_relations WHERE task_id = $1 AND kind = $2
				AND other_id = $3`, []any{from, string(c.stored), to}, &rels)
			if rels != 1 {
				t.Fatalf("no %s relation from %d to %d", c.stored, from, to)
			}
			w.start(t, id)
			if status, submits := w.startOutcome(t, id); status != string(c.status) || submits != c.submits {
				t.Fatalf("after the start: status %s with %d submissions, want %s with %d", status, submits,
					c.status, c.submits)
			}
		})
	}
}
