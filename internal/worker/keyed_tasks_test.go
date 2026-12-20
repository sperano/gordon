package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
)

// fakeGordonTasks holds tasks by their task key.
type fakeGordonTasks struct {
	tasks map[int64]store.GordonTask
	err   error
}

func (f fakeGordonTasks) GordonTaskByKey(_ context.Context, key int64) (store.GordonTask, bool, error) {
	t, ok := f.tasks[key]
	return t, ok, f.err
}

// keyedConfig routes project gordon (id 12), Gordon's service user
// gordon-bot.
func keyedConfig() profile.Config {
	c := profile.Defaults()
	c.Projects = []profile.Project{{Name: "gordon", ID: 12}}
	c.Policy.ServiceUser = "gordon-bot"
	return c
}

// keyedTask reads key from a store holding only g, keyed by its task key.
func keyedTask(t *testing.T, g store.GordonTask) event.Task {
	t.Helper()
	k := KeyedTasks{Config: keyedConfig(), Gordon: fakeGordonTasks{tasks: map[int64]store.GordonTask{g.Row.Key: g}}}
	got, err := k.Task(context.Background(), g.Row.Key)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestKeyedTasksReadsAGordonTaskFromItsRow: a task Gordon created reads
// from its row: its task key as its id, its Gordon id as its index, its
// project's id, its labels with their creators, its agent as its
// one assignee, no bucket, its relations by task key (each once, unknown
// kinds left out), done once closed; Gordon's user is its creator for a
// task Gordon created on its own (a push rule's).
func TestKeyedTasksReadsAGordonTaskFromItsRow(t *testing.T) {
	g := store.GordonTask{ID: 300, Row: store.TaskRow{Key: 300, Project: "gordon", Title: "T",
		Status: store.StatusWontDo, Agent: "claude-opus"}, Description: "<p>D</p>", CreatedKey: "push-task:r/abc",
		Labels: []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}, {Title: "local"}},
		Relations: []store.KeyedRelated{{Kind: store.RelatedParent, Key: 2309, GordonID: 7, Project: "gordon", Title: "P"},
			{Kind: store.RelatedParent, Key: 2309, GordonID: 7, Project: "gordon", Title: "P"},
			{Kind: store.RelatedBlockedBy, Key: 301, GordonID: 301, Project: "other", Title: "B", Done: true},
			{Kind: "unknown", Key: 9}}}
	want := event.Task{ID: 300, GordonID: 300, GordonOnly: true, ProjectID: 12, Title: "T", Description: "<p>D</p>",
		Done: true, Labels: []string{"auto-merge", "local"}, Assignees: []string{"claude-opus"},
		Index: 300, CreatedBy: "gordon-bot", LabelCreators: map[string][]string{"auto-merge": {"eric"}},
		Relations: event.Relations{Parents: []event.Related{{ID: 2309, ProjectID: 12, Title: "P", Index: 7}},
			BlockedBy: []event.Related{{ID: 301, Title: "B", Index: 301, Done: true}}}}
	if got := keyedTask(t, g); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	g.CreatedKey = "major-task:r/dep"
	if got := keyedTask(t, g); got.CreatedBy != "gordon-bot" {
		t.Fatalf("major task creator %q, want gordon-bot", got.CreatedBy)
	}
	g.CreatedKey, g.Row.Agent = "task:12/k", ""
	if got := keyedTask(t, g); got.CreatedBy != "" || !reflect.DeepEqual(got.Assignees, []string{}) {
		t.Fatalf("task created on a command: creator %q, assignees %v; want none", got.CreatedBy, got.Assignees)
	}
}

// TestKeyedTasksReadsAnImportedTaskFromItsRow: a task imported from
// Vikunja reads from its row too, by its task key (its Vikunja id), with
// its Gordon id as its index and its Vikunja creator from the import
// snapshot.
func TestKeyedTasksReadsAnImportedTaskFromItsRow(t *testing.T) {
	g := store.GordonTask{ID: 41, Row: store.TaskRow{Key: 2309, Project: "gordon", Title: "Imported",
		Status: store.StatusBacklog}, Creator: "eric",
		Relations: []store.KeyedRelated{{Kind: store.RelatedSubtask, Key: 300, GordonID: 300, Project: "gordon", Title: "S"}}}
	want := event.Task{ID: 2309, GordonID: 41, GordonOnly: true, ProjectID: 12, Title: "Imported",
		Labels: []string{}, Assignees: []string{}, Index: 41, CreatedBy: "eric",
		Relations: event.Relations{Subtasks: []event.Related{{ID: 300, ProjectID: 12, Title: "S", Index: 300}}}}
	if got := keyedTask(t, g); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	g.CreatedKey = "push-task:r/abc"
	if got := keyedTask(t, g); got.CreatedBy != "gordon-bot" {
		t.Fatalf("push task creator %q, want Gordon's service user", got.CreatedBy)
	}
}

// TestKeyedTasksMissingKeyIsNotFound: a key naming no task is a
// not-found read wrapping store.ErrNoTask, so the router decides
// without it instead of retrying.
func TestKeyedTasksMissingKeyIsNotFound(t *testing.T) {
	_, err := (KeyedTasks{Config: keyedConfig(), Gordon: fakeGordonTasks{}}).Task(context.Background(), 7)
	var uerr *upstream.Error
	if !errors.As(err, &uerr) || uerr.Class != upstream.NotFound || uerr.Provider != taskProvider ||
		!errors.Is(err, store.ErrNoTask) {
		t.Fatalf("missing key: %v, want a %s not-found error wrapping ErrNoTask", err, taskProvider)
	}
}

// TestKeyedTasksReadFailure: a failed store read fails the read with its
// error.
func TestKeyedTasksReadFailure(t *testing.T) {
	down := errors.New("db down")
	_, err := (KeyedTasks{Gordon: fakeGordonTasks{err: down}}).Task(context.Background(), 1)
	if !errors.Is(err, down) {
		t.Fatalf("store read: %v, want %v", err, down)
	}
}

// TestKeyedTasksReadsTheStore: through the real store, a task keyed
// apart from its Gordon id reads by its key with its Gordon id as its
// index, its creator from its created_by column, its account choice from
// its account column, its labels as SetTaskLabel wrote them and
// its relations by task key.
func TestKeyedTasksReadsTheStore(t *testing.T) {
	e := newEnv(t)
	const parent, child = 2309, 2310
	seedTask(t, e, parent, "gordon", "P", store.StatusBacklog)
	seedTask(t, e, child, "gordon", "C", store.StatusDone)
	seedRelation(t, e, child, store.RelationParent, parent)
	storetest.Exec(t, e.dbURL, `UPDATE tasks SET created_by = 'eric', account = 'primary' WHERE task_key = $1`, parent)
	if err := e.store.SetTaskLabel(ctx, parent, "auto-merge", "eric", true, true); err != nil {
		t.Fatal(err)
	}
	gordonParent, gordonChild := rowGordonID(t, e, parent), rowGordonID(t, e, child)
	got, err := (KeyedTasks{Config: keyedConfig(), Gordon: e.store}).Task(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	want := event.Task{ID: parent, GordonID: gordonParent, GordonOnly: true, ProjectID: 12, Title: "P",
		Labels: []string{"auto-merge"}, Assignees: []string{}, Index: gordonParent,
		CreatedBy: "eric", LabelCreators: map[string][]string{"auto-merge": {"eric"}}, Mode: string(store.ModeDo),
		Account: "primary", Relations: event.Relations{Subtasks: []event.Related{{ID: child, ProjectID: 12, Title: "C",
			Index: gordonChild, Done: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
}

// TestKeyedTasksReadsTheModeAndOpsTarget: a task reads its row's mode,
// and an ops task its target too, which routing starts it from.
func TestKeyedTasksReadsTheModeAndOpsTarget(t *testing.T) {
	for _, row := range []store.TaskRow{{Key: 40, Project: "gordon", Mode: store.ModeOps, OpsTarget: "aws"},
		{Key: 41, Project: "gordon", Mode: store.ModeDo}} {
		got := keyedTask(t, store.GordonTask{ID: row.Key, Row: row})
		if got.Mode != string(row.Mode) || got.OpsTarget != row.OpsTarget {
			t.Errorf("task %d read mode %q target %q, want %q %q", row.Key, got.Mode, got.OpsTarget, row.Mode, row.OpsTarget)
		}
	}
}

// TestKeyedTasksReadsTheGlobalChatTask: the global chat task its
// migration created reads with its origin, which the router checks
// before its project (the reserved one, configured nowhere: 0).
func TestKeyedTasksReadsTheGlobalChatTask(t *testing.T) {
	e := newEnv(t)
	id, key, err := e.store.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := (KeyedTasks{Config: keyedConfig(), Gordon: e.store}).Task(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	want := event.Task{ID: key, GordonID: id, GordonOnly: true, Title: "Global chat", Labels: []string{},
		Assignees: []string{}, Index: id, Origin: event.OriginGlobalChat, Mode: string(store.ModeAsk)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
}
