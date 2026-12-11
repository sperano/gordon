package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// Labels of the fake Vikunja the typed create-task tests add.
const (
	discussLabelID = 31
	localLabelID   = 32
)

// newTaskRows is the task rows a create-task reads and stamps: stamped
// are the stamps written, in order; rows what a read finds.
type newTaskRows struct {
	rows    map[int64]store.TaskRow
	stamped []store.TaskRow
	fail    error
}

func (n *newTaskRows) TaskByVikunjaID(_ context.Context, id int64) (int64, store.TaskRow, error) {
	if n.fail != nil {
		return 0, store.TaskRow{}, n.fail
	}
	r, ok := n.rows[id]
	if !ok {
		return 0, store.TaskRow{}, pgx.ErrNoRows
	}
	return id + 1000, r, nil
}

func (n *newTaskRows) WithTaskStatus(context.Context, string, int64, func(context.Context, store.TaskStatus) error) error {
	return errors.New("not a projection")
}

func (n *newTaskRows) StampNewTask(_ context.Context, r store.TaskRow) error {
	if n.fail != nil {
		return n.fail
	}
	if n.rows == nil {
		n.rows = map[int64]store.TaskRow{}
	}
	r.Status = store.StatusBacklog
	n.rows[r.VikunjaID], n.stamped = r, append(n.stamped, r)
	return nil
}

// typedSpec is a discuss task for claude-opus, local, at effort high,
// child of task 40 and blocked by task 41.
func typedSpec() route.NewTaskSpec {
	return route.NewTaskSpec{Title: "Fix the parser", Description: "<p>Do it.</p>", Project: "hollingsworth",
		Agent: "claude-opus", Mode: event.NewTaskDiscuss, Effort: "high", Cores: "cores:8", Memory: "memory:16",
		Labels:    []string{"discuss", route.LocalLabel},
		Relations: []route.NewTaskRelation{{Kind: "parenttask", Other: 40}, {Kind: "blocked", Other: 41}}}
}

func specAction(t *testing.T, spec route.NewTaskSpec) action.Action {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.CreateTask, action.VikunjaProject(3), newTaskCmdKey)
	a.Detail = string(raw)
	return a
}

// typedWorld is a fake Vikunja with the labels and the related tasks of
// typedSpec, and an executor with task rows and a first-message queue.
func typedWorld(t *testing.T) (*fakeVikunja, *Executor, *newTaskRows, *fakeStarts) {
	t.Helper()
	f := pushFake(t)
	f.labels = append(f.labels, Label{ID: discussLabelID, Title: "discuss"}, Label{ID: localLabelID, Title: route.LocalLabel})
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Title: "Blocker"})
	ex := executor(f, nil)
	rows, starts := &newTaskRows{}, &fakeStarts{f: f}
	ex.Tasks, ex.NewTasks, ex.Starts = rows, rows, starts
	return f, ex, rows, starts
}

// createdTask is the one task the action created in project 3 besides the
// related ones.
func createdTask(t *testing.T, f *fakeVikunja) Task {
	t.Helper()
	var out []Task
	for _, task := range pushTasks(f) {
		if task.ID != 40 && task.ID != 41 {
			out = append(out, task)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d created tasks, want 1: %+v", len(out), out)
	}
	return out[0]
}

func labelTitles(t Task) []string {
	var out []string
	for _, l := range t.Labels {
		out = append(out, l.Title)
	}
	return out
}

// TestCreateTaskSetsItsTypedFields: the task is created assigned to its
// agent, then labelled, related and its row stamped with what Vikunja
// cannot carry; a second run writes nothing.
func TestCreateTaskSetsItsTypedFields(t *testing.T) {
	f, ex, rows, starts := typedWorld(t)
	a := specAction(t, typedSpec())
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	task := createdTask(t, f)
	if !agentAssigned(task, "claude-opus") || !reflect.DeepEqual(labelTitles(task), []string{"discuss", route.LocalLabel}) ||
		!related(task, route.NewTaskRelation{Kind: "parenttask", Other: 40}) ||
		!related(task, route.NewTaskRelation{Kind: "blocked", Other: 41}) {
		t.Fatalf("task %+v, want claude-opus, discuss and local, child of 40, blocked by 41", task)
	}
	want := store.TaskRow{VikunjaID: task.ID, Project: "hollingsworth", Title: "Fix the parser", Status: store.StatusBacklog,
		Mode: store.ModeDiscuss, Agent: "claude-opus", Effort: "high", Cores: "cores:8", Memory: "memory:16", Local: true}
	// The row's description is the spec's HTML, without the mark line.
	description := "<p>Do it.</p>"
	want.Description = &description
	if !reflect.DeepEqual(rows.stamped, []store.TaskRow{want}) {
		t.Fatalf("stamped %+v, want %+v", rows.stamped, want)
	}
	if len(starts.queued) != 0 {
		t.Fatalf("queued %+v, want nothing: the task is saved for later", starts.queued)
	}
	writes := len(f.writes)
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.writes) != writes || len(rows.stamped) != 1 {
		t.Fatalf("second Execute: %v, writes %v, stamps %d; want nothing new", err, f.writes[writes:], len(rows.stamped))
	}
}

// TestCreateTaskWithoutADescriptionLeavesItUnset: a task created without
// a description stamps none, so the task sync can still fill the row.
func TestCreateTaskWithoutADescriptionLeavesItUnset(t *testing.T) {
	_, ex, rows, _ := typedWorld(t)
	spec := typedSpec()
	spec.Description = ""
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatal(err)
	}
	if len(rows.stamped) != 1 || rows.stamped[0].Description != nil {
		t.Fatalf("stamped %+v, want one row without a description", rows.stamped)
	}
}

// TestCreateTaskQueuesItsFirstMessage: a sent task's start or ask is
// queued once, after the row is stamped, under a key of its own.
func TestCreateTaskQueuesItsFirstMessage(t *testing.T) {
	cases := map[string]struct {
		edit func(*route.NewTaskSpec)
		want event.Command
	}{
		"start": {func(s *route.NewTaskSpec) { s.Then = route.ThenStart },
			event.Command{Key: "gordon-new-task", Name: event.CommandStart, Agent: "claude-opus"}},
		"ask": {func(s *route.NewTaskSpec) {
			s.Mode, s.Labels, s.Then, s.Message = event.NewTaskAsk, nil, route.ThenAsk, "why?"
		},
			event.Command{Key: "gordon-new-task", Name: event.CommandAsk, Text: "why?"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex, rows, starts := typedWorld(t)
			spec := typedSpec()
			c.edit(&spec)
			a := specAction(t, spec)
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			task := createdTask(t, f)
			if len(starts.queued) != 1 || len(rows.stamped) != 1 {
				t.Fatalf("queued %+v, stamped %+v; want one of each", starts.queued, rows.stamped)
			}
			d := starts.queued[0]
			var got event.Command
			if err := json.Unmarshal(d.Body, &got); err != nil {
				t.Fatal(err)
			}
			c.want.Task = task.ID
			if !reflect.DeepEqual(got, c.want) || d.DeliveryKey != c.want.DeliveryKey() ||
				d.Headers[store.SyntheticHeader] != store.SyntheticNewTask {
				t.Fatalf("queued %+v (%+v), want %+v marked synthetic", got, d, c.want)
			}
			if applied, err := ex.Recover(ctx, a); err != nil || !applied {
				t.Fatalf("Recover = %v, %v, want applied", applied, err)
			}
			if err := ex.Execute(ctx, a); err != nil || len(starts.queued) != 1 {
				t.Fatalf("second Execute: %v, queued %d; want the one", err, len(starts.queued))
			}
		})
	}
}

// TestCreateTaskStampsAnAskRow: an ask task carries no label; its row's
// mode is the stamp's.
func TestCreateTaskStampsAnAskRow(t *testing.T) {
	f, ex, rows, _ := typedWorld(t)
	spec := typedSpec()
	spec.Mode, spec.Labels, spec.Effort = event.NewTaskAsk, nil, ""
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatal(err)
	}
	if task := createdTask(t, f); len(task.Labels) != 0 || len(rows.stamped) != 1 || rows.stamped[0].Mode != store.ModeAsk ||
		rows.stamped[0].Effort != "" {
		t.Fatalf("task %+v, stamped %+v; want no label and an ask row with the agent's own effort", task, rows.stamped)
	}
}

// TestCreateTaskResumesAfterEachLostStep: whichever write is lost, the
// action is not applied until the retry finished the setup, and the
// retry repeats no write that landed.
func TestCreateTaskResumesAfterEachLostStep(t *testing.T) {
	for _, lost := range []string{`PUT ^/projects/(\d+)/tasks$`, `PUT ^/tasks/(\d+)/labels$`, `PUT ^/tasks/(\d+)/relations$`} {
		t.Run(lost, func(t *testing.T) {
			f, ex, rows, starts := typedWorld(t)
			spec := typedSpec()
			spec.Then = route.ThenStart
			a := specAction(t, spec)
			f.failNext[lost] = true
			if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
				t.Fatalf("lost write: %v, want an ambiguous error", err)
			}
			if applied, err := ex.Recover(ctx, a); err != nil || applied {
				t.Fatalf("Recover = %v, %v, want not applied: the setup is not finished", applied, err)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			task := createdTask(t, f)
			if len(task.Labels) != 2 || len(task.Assignees) != 1 || len(task.RelatedTasks["parenttask"]) != 1 ||
				len(task.RelatedTasks["blocked"]) != 1 || len(rows.stamped) != 1 || len(starts.queued) != 1 {
				t.Fatalf("task %+v, stamped %d, queued %d; want each write once", task, len(rows.stamped), len(starts.queued))
			}
			if applied, err := ex.Recover(ctx, a); err != nil || !applied {
				t.Fatalf("Recover after = %v, %v, want applied", applied, err)
			}
		})
	}
}

// TestCreateTaskCreatesNothingItCannotSetUp: a label or an agent user
// Gordon cannot see, or a related task that does not exist, refuses the
// action before the task is created.
func TestCreateTaskCreatesNothingItCannotSetUp(t *testing.T) {
	cases := map[string]func(*route.NewTaskSpec){
		"label":   func(s *route.NewTaskSpec) { s.Labels = []string{"unseen"} },
		"agent":   func(s *route.NewTaskSpec) { s.Agent = "gpt-sol" },
		"related": func(s *route.NewTaskSpec) { s.Relations = []route.NewTaskRelation{{Kind: "related", Other: 99}} },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex, rows, _ := typedWorld(t)
			spec := typedSpec()
			edit(&spec)
			if err := ex.Execute(ctx, specAction(t, spec)); !worker.IsPermanent(err) {
				t.Fatalf("Execute = %v, want permanent", err)
			}
			if len(pushTasks(f)) != 2 || len(f.writes) != 0 || len(rows.stamped) != 0 {
				t.Fatalf("writes %v, stamps %v; want none", f.writes, rows.stamped)
			}
		})
	}
}

// TestCreateTaskStampOverridesTheSyncsRow: a row the task sync inserted
// first (the project's default effort, mode do) is stamped; a started
// task's row is left to its run.
func TestCreateTaskStampOverridesTheSyncsRow(t *testing.T) {
	f, ex, rows, _ := typedWorld(t)
	spec := typedSpec()
	spec.Mode, spec.Labels, spec.Effort, spec.Relations = event.NewTaskAsk, nil, "", nil
	f.put(Task{ID: 50, ProjectID: 3, Title: spec.Title, CreatedBy: User{Username: gordon},
		Description: "<p>Do it.</p>\n" + newTaskMarkLine, Assignees: []User{{ID: 7, Username: "claude-opus"}}})
	rows.rows = map[int64]store.TaskRow{50: {VikunjaID: 50, Status: store.StatusBacklog, Mode: store.ModeDo, Effort: "medium"}}
	a := specAction(t, spec)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied: the row lacks the stamp", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(rows.stamped) != 1 || rows.stamped[0].Mode != store.ModeAsk {
		t.Fatalf("Execute = %v, stamped %+v; want the ask stamp", err, rows.stamped)
	}
	rows.rows[50], rows.stamped = store.TaskRow{VikunjaID: 50, Status: store.StatusRunning, Mode: store.ModeDo}, nil
	if applied, err := ex.Recover(ctx, a); err != nil || !applied || len(rows.stamped) != 0 {
		t.Fatalf("Recover of a started task = %v, %v, want applied without a stamp", applied, err)
	}
}

// TestCreateTaskLeavesADoneTaskAlone: a task closed before its setup
// finished is applied, and nothing more is written to it.
// TestCreateTaskRecordsADoneTaskWithoutSettingItUp: a task closed
// between a failed attempt and its retry is still stamped and recorded
// in its parent's thread, but gets no Vikunja write and no first
// message; it is applied only once both are written.
func TestCreateTaskRecordsADoneTaskWithoutSettingItUp(t *testing.T) {
	f, ex, rows, starts := typedWorld(t)
	branches := &fakeBranches{}
	ex.Branches = branches
	spec := branchSpec()
	spec.Then = route.ThenStart
	f.put(Task{ID: 50, ProjectID: 3, Title: spec.Title, CreatedBy: User{Username: gordon}, Done: true,
		Description: "<p>Do it.</p>\n" + newTaskMarkLine})
	a := specAction(t, spec)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.createNewTask(ctx, a); err != nil || len(f.writes) != 0 || len(starts.queued) != 0 {
		t.Fatalf("createNewTask = %v, writes %v, queued %v; want no write and no message", err, f.writes, starts.queued)
	}
	if len(rows.stamped) != 1 || rows.stamped[0].VikunjaID != 50 {
		t.Fatalf("stamped %+v, want task 50", rows.stamped)
	}
	if len(branches.recorded) != 1 || branches.recorded[0].Ref != "task/1050" {
		t.Fatalf("recorded %+v, want the branch to task/1050", branches.recorded)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestCreateTaskNeedsItsRowsAndItsQueue: without a row writer or a
// first-message queue the action fails for good once the task is set up,
// and a failing one is retried.
func TestCreateTaskNeedsItsRowsAndItsQueue(t *testing.T) {
	down := errors.New("database down")
	sent := typedSpec()
	sent.Then = route.ThenStart
	cases := map[string]struct {
		spec      route.NewTaskSpec
		edit      func(*Executor, *newTaskRows)
		want      error
		permanent bool
	}{
		"no row reader": {typedSpec(), func(ex *Executor, _ *newTaskRows) { ex.Tasks = nil }, errNoNewTaskRows, true},
		"no row writer": {typedSpec(), func(ex *Executor, _ *newTaskRows) { ex.NewTasks = nil }, errNoNewTaskRows, true},
		"no queue":      {sent, func(ex *Executor, _ *newTaskRows) { ex.Starts = nil }, errNoFirstQueue, true},
		"rows down":     {typedSpec(), func(_ *Executor, r *newTaskRows) { r.fail = down }, down, false},
		"queue down":    {sent, func(ex *Executor, _ *newTaskRows) { ex.Starts.(*fakeStarts).fail = down }, down, false},
		"unknown then":  {func() route.NewTaskSpec { s := typedSpec(); s.Then = "later"; return s }(), func(*Executor, *newTaskRows) {}, nil, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, ex, rows, _ := typedWorld(t)
			c.edit(ex, rows)
			err := ex.Execute(ctx, specAction(t, c.spec))
			if err == nil || worker.IsPermanent(err) != c.permanent || (c.want != nil && !errors.Is(err, c.want)) {
				t.Fatalf("Execute = %v, want %v (permanent %v)", err, c.want, c.permanent)
			}
		})
	}
}

// TestFirstMessageIsOnePerTask: the first message's delivery key names
// the task alone, so a second create-task action of the same task (a
// recovery) queues none other.
func TestFirstMessageIsOnePerTask(t *testing.T) {
	spec := typedSpec()
	spec.Then = route.ThenStart
	d, ok, err := firstMessage(77, spec)
	if err != nil || !ok || d.DeliveryKey != "command/task/77/gordon-new-task" || d.Kind != event.CommandTask {
		t.Fatalf("firstMessage = %+v, %v, %v", d, ok, err)
	}
	if _, ok, err := firstMessage(77, typedSpec()); ok || err != nil {
		t.Fatalf("a saved task has a first message: %v, %v", ok, err)
	}
}
