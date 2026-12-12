package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// fakeGordonTasks holds Gordon-only tasks by key and the Gordon-held
// relations of any task, by its key.
type fakeGordonTasks struct {
	tasks map[int64]store.GordonTask
	rels  map[int64][]store.KeyedRelated
	err   error
}

func (f fakeGordonTasks) GordonTaskByKey(_ context.Context, key int64) (store.GordonTask, bool, error) {
	t, ok := f.tasks[key]
	return t, ok, f.err
}

func (f fakeGordonTasks) GordonRelationsOf(_ context.Context, key int64) ([]store.KeyedRelated, error) {
	return f.rels[key], f.err
}

// keyedConfig routes project gordon (Vikunja 12), Gordon's service user
// gordon-bot.
func keyedConfig() profile.Config {
	c := profile.Defaults()
	c.Projects = []profile.Project{{Name: "gordon", VikunjaID: 12}}
	c.Policy.VikunjaServiceUser = "gordon-bot"
	return c
}

// TestKeyedTasksReadsAGordonOnlyTaskFromItsRow: a Gordon-only task reads
// from its row, never from Vikunja: its project's Vikunja id, its labels
// with their creators, its agent as its one assignee, no bucket, its
// relations by task key, done once closed; Gordon's user is its creator
// only for a task Gordon created on its own.
func TestKeyedTasksReadsAGordonOnlyTaskFromItsRow(t *testing.T) {
	g := store.GordonTask{ID: 300, Row: store.TaskRow{Project: "gordon", Title: "T", Status: store.StatusWontDo,
		Agent: "claude-opus"}, Description: "<p>D</p>", CreatedKey: "push-task:r/abc",
		Labels: []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}, {Title: "local"}},
		Relations: []store.KeyedRelated{{Kind: store.RelatedParent, Key: 2309, GordonID: 7, Project: "gordon", Title: "P"},
			{Kind: store.RelatedBlockedBy, Key: 301, GordonID: 301, Project: "other", Title: "B", Done: true}}}
	vikunja := &fakeTasks{down: true}
	k := KeyedTasks{Config: keyedConfig(), Vikunja: vikunja, Gordon: fakeGordonTasks{tasks: map[int64]store.GordonTask{300: g}}}
	got, err := k.Task(context.Background(), 300)
	if err != nil {
		t.Fatal(err)
	}
	want := event.Task{ID: 300, GordonID: 300, GordonOnly: true, ProjectID: 12, Title: "T", Description: "<p>D</p>",
		Done: true, Labels: []string{"auto-merge", "local"}, Assignees: []string{"claude-opus"}, Buckets: []string{},
		Index: 300, CreatedBy: "gordon-bot", LabelCreators: map[string][]string{"auto-merge": {"eric"}},
		Relations: event.Relations{Parents: []event.Related{{ID: 2309, ProjectID: 12, Title: "P", Index: 7}},
			BlockedBy: []event.Related{{ID: 301, Title: "B", Index: 301, Done: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	if vikunja.reads != 0 {
		t.Fatalf("Vikunja read %d times, want never", vikunja.reads)
	}
	g.CreatedKey, g.Row.Agent = "task:12/k", ""
	k.Gordon = fakeGordonTasks{tasks: map[int64]store.GordonTask{300: g}}
	if got, _ := k.Task(context.Background(), 300); got.CreatedBy != "" || len(got.Assignees) != 0 {
		t.Fatalf("task created on a command: creator %q, assignees %v; want none", got.CreatedBy, got.Assignees)
	}
}

// TestKeyedTasksAddsGordonRelationsToAVikunjaTask: a task Vikunja holds
// reads from Vikunja, with its relations to Gordon-only tasks added, each
// once.
func TestKeyedTasksAddsGordonRelationsToAVikunjaTask(t *testing.T) {
	vikunja := &fakeTasks{tasks: map[int64]event.Task{2309: {ID: 2309, ProjectID: 12,
		Relations: event.Relations{Subtasks: []event.Related{{ID: 2310}}}}}}
	rels := map[int64][]store.KeyedRelated{2309: {{Kind: store.RelatedSubtask, Key: 300, GordonID: 300, Project: "gordon",
		Title: "S"}, {Kind: store.RelatedSubtask, Key: 2310}, {Kind: "unknown", Key: 9}}}
	k := KeyedTasks{Config: keyedConfig(), Vikunja: vikunja, Gordon: fakeGordonTasks{rels: rels}}
	got, err := k.Task(context.Background(), 2309)
	if err != nil {
		t.Fatal(err)
	}
	want := []event.Related{{ID: 2310}, {ID: 300, ProjectID: 12, Title: "S", Index: 300}}
	if !reflect.DeepEqual(got.Relations.Subtasks, want) || got.GordonOnly {
		t.Fatalf("subtasks %+v (Gordon-only %v), want %+v", got.Relations.Subtasks, got.GordonOnly, want)
	}
}

// TestKeyedTasksReadFailures: a failed Gordon read, a failed Vikunja read
// and a failed relation read each fail the read.
func TestKeyedTasksReadFailures(t *testing.T) {
	down := errors.New("db down")
	ctx := context.Background()
	if _, err := (KeyedTasks{Vikunja: &fakeTasks{}, Gordon: fakeGordonTasks{err: down}}).Task(ctx, 1); !errors.Is(err, down) {
		t.Errorf("Gordon read: %v", err)
	}
	if _, err := (KeyedTasks{Vikunja: &fakeTasks{down: true}, Gordon: fakeGordonTasks{}}).Task(ctx, 1); upstream.ClassOf(err) != upstream.Unavailable {
		t.Errorf("Vikunja read: %v, want unavailable", err)
	}
	vikunja := &fakeTasks{tasks: map[int64]event.Task{1: {ID: 1}}}
	failRels := fakeGordonTasks{}
	k := KeyedTasks{Vikunja: vikunja, Gordon: relsDown{failRels, down}}
	if _, err := k.Task(ctx, 1); !errors.Is(err, down) {
		t.Errorf("relation read: %v", err)
	}
}

// relsDown fails the relation reads only.
type relsDown struct {
	fakeGordonTasks
	err error
}

func (r relsDown) GordonRelationsOf(context.Context, int64) ([]store.KeyedRelated, error) {
	return nil, r.err
}
