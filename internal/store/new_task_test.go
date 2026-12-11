package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// newTaskRow is the row a create-task stamps: an ask task for gpt-sol at
// the agent's own effort.
func newTaskRow(id int64) store.TaskRow {
	return store.TaskRow{VikunjaID: id, Project: "gordon", Title: "T", Mode: store.ModeAsk, Agent: "gpt-sol",
		Cores: "cores:8", Memory: "memory:16", Local: true}
}

// TestStampNewTaskInsertsTheRow: the stamp of a task the sync has not
// read yet is its row, in the backlog, its empty effort NULL whatever
// the project's default, its fix-suggestions flag the project's (off).
func TestStampNewTaskInsertsTheRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeDo, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	row := newTaskRow(1)
	for range 2 { // a repeated stamp changes nothing
		if err := s.StampNewTask(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	want := row
	want.Status = store.StatusBacklog
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got != want {
		t.Fatalf("task = %+v, %v; want %+v", got, err, want)
	}
	if _, effort := agentEffortNull(t, dbURL, 1); !effort {
		t.Fatal("effort is set, want NULL: the agent's own, not the project's default")
	}
}

// TestStampNewTaskFixSuggestionsWithoutSettings: a task of a project
// without settings is stamped with fix suggestions on.
func TestStampNewTaskFixSuggestionsWithoutSettings(t *testing.T) {
	s, _ := storetest.Open(t)
	if err := s.StampNewTask(ctx, newTaskRow(1)); err != nil {
		t.Fatal(err)
	}
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || !got.FixSuggestions {
		t.Fatalf("task = %+v, %v; want fix suggestions on", got, err)
	}
}

// TestStampNewTaskOverridesTheSyncsRow: a row the sync inserted first
// (the project's default effort, mode do) takes the stamp's mode, agent
// effort and resource choices and keeps its status; then the sync, which reads the task
// as do with no effort, keeps the row an ask one at its effort.
func TestStampNewTaskOverridesTheSyncsRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeDo, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	synced := store.TaskRow{VikunjaID: 1, Project: "gordon", Title: "T", Mode: store.ModeDo, Agent: "gpt-sol", Local: true}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{synced}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'running' WHERE vikunja_id = 1`)
	stamp := newTaskRow(1)
	stamp.Effort = "xhigh"
	if err := s.StampNewTask(ctx, stamp); err != nil {
		t.Fatal(err)
	}
	want := stamp
	want.Status = store.StatusRunning
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got != want {
		t.Fatalf("stamped task = %+v, %v; want %+v", got, err, want)
	}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{synced}, nil); n != 0 || err != nil {
		t.Fatalf("SyncTasks after the stamp = %d, %v; want 0: an ask row Vikunja reads as do is unchanged", n, err)
	}
	if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got != want {
		t.Fatalf("synced task = %+v, %v; want %+v", got, err, want)
	}
}

// TestSyncTasksKeepsAskOnlyWhileVikunjaSaysDo: a mode Vikunja can say
// (discuss, by its label) replaces an ask row's, and a later do does not
// bring ask back.
func TestSyncTasksKeepsAskOnlyWhileVikunjaSaysDo(t *testing.T) {
	s, _ := storetest.Open(t)
	if err := s.StampNewTask(ctx, newTaskRow(1)); err != nil {
		t.Fatal(err)
	}
	read := newTaskRow(1)
	for _, c := range []struct{ vikunja, want store.TaskMode }{{store.ModeDo, store.ModeAsk},
		{store.ModeDiscuss, store.ModeDiscuss}, {store.ModeDo, store.ModeDo}} {
		read.Mode = c.vikunja
		if _, err := s.SyncTasks(ctx, []store.TaskRow{read}, nil); err != nil {
			t.Fatal(err)
		}
		if _, got, err := s.TaskByVikunjaID(ctx, 1); err != nil || got.Mode != c.want {
			t.Fatalf("Vikunja says %s: mode %s, %v; want %s", c.vikunja, got.Mode, err, c.want)
		}
	}
}

// TestWorkerRoleStampsANewTaskAndQueuesItsFirstMessage: the worker role
// may write the stamp and queue the created task's ask.
func TestWorkerRoleStampsANewTaskAndQueuesItsFirstMessage(t *testing.T) {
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
	if err := ws.StampNewTask(ctx, newTaskRow(1)); err != nil {
		t.Fatalf("worker StampNewTask = %v", err)
	}
	if err := ws.StampNewTask(ctx, store.TaskRow{VikunjaID: 1, Project: "gordon", Title: "T", Mode: store.ModeDo}); err != nil {
		t.Fatalf("worker StampNewTask over a row = %v", err)
	}
	d, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: 1, Name: event.CommandAsk, Text: "why?"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{d}); n != 1 || err != nil {
		t.Fatalf("worker Enqueue of the ask = %d, %v; want 1", n, err)
	}
	if queued, err := ws.Queued(ctx, d.DeliveryKey); !queued || err != nil {
		t.Fatalf("Queued = %v, %v", queued, err)
	}
}

// TestNewTaskCommand: a created task's first message is a synthetic
// command delivery keyed by its task; one Validate refuses is an error.
func TestNewTaskCommand(t *testing.T) {
	d, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: 41, Name: event.CommandAsk, Text: "why?"})
	if err != nil {
		t.Fatal(err)
	}
	const key = "command/task/41/gordon-new-task"
	if d.Source != event.SourceCommand || d.DeliveryKey != key || d.RequestKey != key || d.Kind != event.CommandTask ||
		d.Headers[store.SyntheticHeader] != store.SyntheticNewTask || len(d.Headers) != 1 ||
		string(d.Body) != `{"key":"gordon-new-task","task":41,"command":"ask","text":"why?"}` {
		t.Fatalf("NewTaskCommand = %+v", d)
	}
	if _, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: 41, Name: event.CommandAsk}); err == nil {
		t.Fatal("NewTaskCommand of an ask without a text: no error")
	}
}
