package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
)

// fakeGordonTasks holds tasks by their Gordon id.
type fakeGordonTasks struct {
	tasks map[int64]store.GordonTask
	err   error
}

func (f fakeGordonTasks) GordonTaskByID(_ context.Context, id int64) (store.GordonTask, bool, error) {
	t, ok := f.tasks[id]
	return t, ok, f.err
}

// rowConfig routes project gordon (id 12), Gordon's service user
// gordon-bot.
func rowConfig() profile.Config {
	c := profiletest.Defaults()
	c.Projects = []profile.Project{{Name: "gordon", ID: 12}}
	c.Policy.ServiceUser = "gordon-bot"
	return c
}

// rowTask reads g from a store holding only g, by its Gordon id.
func rowTask(t *testing.T, g store.GordonTask) event.Task {
	t.Helper()
	k := RowTasks{Config: rowConfig(), Gordon: fakeGordonTasks{tasks: map[int64]store.GordonTask{g.Row.ID: g}}}
	got, err := k.Task(context.Background(), g.Row.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestRowTasksReadsAGordonTaskFromItsRow: a task Gordon created reads
// from its row: its Gordon id as its id and its index, its
// project's id, its labels with their creators, its agent as its
// one assignee, no bucket, its relations by Gordon id (each once, unknown
// kinds left out), done once closed; Gordon's user is its creator for a
// task Gordon created on its own (a push rule's).
func TestRowTasksReadsAGordonTaskFromItsRow(t *testing.T) {
	g := store.GordonTask{ID: 300, Row: store.TaskRow{ID: 300, Project: "gordon", Title: "T",
		Status: store.StatusWontDo, Agent: "claude-opus"}, Description: "<p>D</p>", CreatedKey: "push-task:r/abc",
		Labels: []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}, {Title: "local"}},
		Relations: []store.RelatedRef{{Kind: store.RelatedParent, ID: 7, Project: "gordon", Title: "P"},
			{Kind: store.RelatedParent, ID: 7, Project: "gordon", Title: "P"},
			{Kind: store.RelatedBlockedBy, ID: 301, Project: "other", Title: "B", Done: true},
			{Kind: "unknown", ID: 9}}}
	want := event.Task{ID: 300, GordonOnly: true, ProjectID: 12, Title: "T", Description: "<p>D</p>",
		Done: true, Labels: []string{"auto-merge", "local"}, Assignees: []string{"claude-opus"},
		Index: 300, CreatedBy: "gordon-bot", LabelCreators: map[string][]string{"auto-merge": {"eric"}},
		Relations: event.Relations{Parents: []event.Related{{ID: 7, ProjectID: 12, Title: "P", Index: 7}},
			BlockedBy: []event.Related{{ID: 301, Title: "B", Index: 301, Done: true}}}}
	if got := rowTask(t, g); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	g.CreatedKey = "major-task:r/dep"
	if got := rowTask(t, g); got.CreatedBy != "gordon-bot" {
		t.Fatalf("major task creator %q, want gordon-bot", got.CreatedBy)
	}
	g.CreatedKey, g.Row.Agent = "task:12/k", ""
	if got := rowTask(t, g); got.CreatedBy != "" || !reflect.DeepEqual(got.Assignees, []string{}) {
		t.Fatalf("task created on a command: creator %q, assignees %v; want none", got.CreatedBy, got.Assignees)
	}
}

// TestRowTasksReadsAnImportedTaskFromItsRow: a task imported from
// Vikunja reads from its row too, by its Gordon id, with its creator
// from the import snapshot.
func TestRowTasksReadsAnImportedTaskFromItsRow(t *testing.T) {
	g := store.GordonTask{ID: 41, Row: store.TaskRow{ID: 41, Project: "gordon", Title: "Imported",
		Status: store.StatusBacklog}, Creator: "eric",
		Relations: []store.RelatedRef{{Kind: store.RelatedSubtask, ID: 300, Project: "gordon", Title: "S"}}}
	want := event.Task{ID: 41, GordonOnly: true, ProjectID: 12, Title: "Imported",
		Labels: []string{}, Assignees: []string{}, Index: 41, CreatedBy: "eric",
		Relations: event.Relations{Subtasks: []event.Related{{ID: 300, ProjectID: 12, Title: "S", Index: 300}}}}
	if got := rowTask(t, g); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	g.CreatedKey = "push-task:r/abc"
	if got := rowTask(t, g); got.CreatedBy != "gordon-bot" {
		t.Fatalf("push task creator %q, want Gordon's service user", got.CreatedBy)
	}
}

// TestRowTasksMissingIDIsNotFound: an id naming no task is a
// not-found read wrapping store.ErrNoTask, so the router decides
// without it instead of retrying.
func TestRowTasksMissingIDIsNotFound(t *testing.T) {
	_, err := (RowTasks{Config: rowConfig(), Gordon: fakeGordonTasks{}}).Task(context.Background(), 7)
	var uerr *upstream.Error
	if !errors.As(err, &uerr) || uerr.Class != upstream.NotFound || uerr.Provider != taskProvider ||
		!errors.Is(err, store.ErrNoTask) {
		t.Fatalf("missing id: %v, want a %s not-found error wrapping ErrNoTask", err, taskProvider)
	}
}

// TestRowTasksReadFailure: a failed store read fails the read with its
// error.
func TestRowTasksReadFailure(t *testing.T) {
	down := errors.New("db down")
	_, err := (RowTasks{Gordon: fakeGordonTasks{err: down}}).Task(context.Background(), 1)
	if !errors.Is(err, down) {
		t.Fatalf("store read: %v, want %v", err, down)
	}
}

// TestRowTasksReadsTheStore: through the real store, a task reads by its
// Gordon id as its id and index, its creator from its created_by column,
// its account choice and effort from their columns, its labels as SetTaskLabel
// wrote them and its relations by Gordon id.
func TestRowTasksReadsTheStore(t *testing.T) {
	e := newEnv(t)
	const parent, child = 2309, 2310
	seedTask(t, e, parent, "gordon", "P", store.StatusBacklog)
	seedTask(t, e, child, "gordon", "C", store.StatusDone)
	seedRelation(t, e, child, store.RelationParent, parent)
	storetest.Exec(t, e.dbURL, `UPDATE tasks SET created_by = 'eric', account = 'primary', effort = 'high' WHERE id = $1`, parent)
	if err := e.store.SetTaskLabel(ctx, parent, "auto-merge", "eric", true, true); err != nil {
		t.Fatal(err)
	}
	got, err := (RowTasks{Config: rowConfig(), Gordon: e.store}).Task(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	want := event.Task{ID: parent, GordonOnly: true, ProjectID: 12, Title: "P",
		Labels: []string{"auto-merge"}, Assignees: []string{}, Index: parent,
		CreatedBy: "eric", LabelCreators: map[string][]string{"auto-merge": {"eric"}}, Mode: string(store.ModeDo),
		Account: "primary", Effort: "high", Relations: event.Relations{Subtasks: []event.Related{{ID: child, ProjectID: 12, Title: "C",
			Index: child, Done: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
}

// TestRowTasksReadsTheModeAndOpsTarget: a task reads its row's mode,
// and an ops task its target too, which routing starts it from.
func TestRowTasksReadsTheModeAndOpsTarget(t *testing.T) {
	for _, row := range []store.TaskRow{{ID: 40, Project: "gordon", Mode: store.ModeOps, OpsTarget: "aws"},
		{ID: 41, Project: "gordon", Mode: store.ModeDo}} {
		got := rowTask(t, store.GordonTask{ID: row.ID, Row: row})
		if got.Mode != string(row.Mode) || got.OpsTarget != row.OpsTarget {
			t.Errorf("task %d read mode %q target %q, want %q %q", row.ID, got.Mode, got.OpsTarget, row.Mode, row.OpsTarget)
		}
	}
}

// TestRowTasksReadsTheGlobalChatTask: the global chat task its
// migration created reads with its origin, which the router checks
// before its project (the reserved one, configured nowhere: 0).
func TestRowTasksReadsTheGlobalChatTask(t *testing.T) {
	e := newEnv(t)
	id, err := e.store.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := (RowTasks{Config: rowConfig(), Gordon: e.store}).Task(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := event.Task{ID: id, GordonOnly: true, Title: "Global chat", Labels: []string{},
		Assignees: []string{}, Index: id, Origin: event.OriginGlobalChat, Mode: string(store.ModeAsk)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
}
