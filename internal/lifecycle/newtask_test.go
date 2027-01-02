package lifecycle

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// newTaskCmdKey is the command key of the create-task actions.
const newTaskCmdKey = "web-k1"

// typedSpec is a do task for claude-opus on account primary, local, at
// effort high and priority urgent, child of task 40 and blocked by task 41 (both imported).
func typedSpec() route.NewTaskSpec {
	return route.NewTaskSpec{Title: "Fix the parser", Description: "<p>Do it.</p>", Project: "hollingsworth",
		Agent: "claude-opus", Mode: event.NewTaskDo, Effort: "high", Priority: event.PriorityUrgent, Cores: "cores:8",
		Memory: "memory:16", Account: "primary",
		Labels:    []string{"chain", route.LocalLabel},
		Relations: []route.NewTaskRelation{{Kind: "parenttask", Other: 40}, {Kind: "blocked", Other: 41}}}
}

func specAction(t *testing.T, spec route.NewTaskSpec) action.Action {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.CreateTask, action.TaskProject(3), newTaskCmdKey)
	a.Detail = string(raw)
	return a
}

// typedWorld is an executor whose store holds tasks 40 (running) and 41
// imported from Vikunja, creating in Gordon,
// with a first-message queue.
func typedWorld(t *testing.T) (*fake, *Executor, *fakeGordon, *fakeStarts) {
	t.Helper()
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Title: "Blocker"})
	f.g.setStatus(40, store.StatusRunning)
	return f, executor(f, nil), f.g, f.starts
}

// onlyCreated is the one Gordon-only task the fake holds.
func onlyCreated(t *testing.T, g *fakeGordon) int64 {
	t.Helper()
	ids := g.ids()
	if len(ids) != 1 {
		t.Fatalf("%d created tasks, want 1", len(ids))
	}
	return ids[0]
}

// TestCreateTask: the task is created in Gordon alone, under the
// action's create key, with its typed fields, its labels as Gordon's
// user made them and its relations by Gordon id, and once done the action
// is recovered as applied.
func TestCreateTask(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	a := specAction(t, typedSpec())
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v; want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	got := g.get(id)
	want := gordonTask{createKey: "task:3/" + newTaskCmdKey, desc: "<p>Do it.</p>", row: store.TaskRow{ID: id,
		Project: "hollingsworth", Title: "Fix the parser", Status: store.StatusBacklog, Mode: store.ModeDo,
		Agent: "claude-opus", Effort: "high", Priority: store.PriorityUrgent, Cores: "cores:8", Memory: "memory:16",
		Account: "primary", Local: true},
		labels: []store.TaskLabel{{Title: "chain", CreatedBy: gordon}, {Title: route.LocalLabel, CreatedBy: gordon}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	gt, _, _ := g.GordonTaskByID(ctx, id)
	wantRels := []store.RelatedRef{{Kind: store.RelatedBlockedBy, ID: 41, Project: "gordon", Title: "Blocker"},
		{Kind: store.RelatedParent, ID: 40, Project: "gordon", Title: "Parent"}}
	if !reflect.DeepEqual(gt.Relations, wantRels) {
		t.Fatalf("relations %+v, want %+v", gt.Relations, wantRels)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v; want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(g.ids()) != 1 {
		t.Fatalf("repeated Execute: %v, %d tasks; want the one", err, len(g.ids()))
	}
}

// TestCreateTaskWithoutAProjectNameTakesTheConfigured: a spec without a
// project's name (an older action's) takes the configured project's.
func TestCreateTaskWithoutAProjectNameTakesTheConfigured(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	spec := typedSpec()
	spec.Project, spec.Relations = "", nil
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatal(err)
	}
	if got := g.get(onlyCreated(t, g)).row.Project; got != "gordon" {
		t.Fatalf("project %q, want gordon", got)
	}
}

// TestCreateTaskAddsTheTrustedAutoMergeLabel: an auto-merge task carries
// the label as its trusted creator made it.
func TestCreateTaskAddsTheTrustedAutoMergeLabel(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	spec := typedSpec()
	spec.Labels, spec.Relations, spec.AutoMergeLabel = nil, nil, ex.Policy.AutoMergeLabel
	if err := ex.Execute(ctx, specAction(t, spec)); err != nil {
		t.Fatal(err)
	}
	want := []store.TaskLabel{{Title: ex.Policy.AutoMergeLabel, CreatedBy: ex.Policy.AutoMergeLabelCreator}}
	if got := g.get(onlyCreated(t, g)); !reflect.DeepEqual(got.labels, want) || !got.row.AutoMerge {
		t.Fatalf("labels %+v, auto-merge %v; want %+v, the flag on", got.labels, got.row.AutoMerge, want)
	}
}

// TestCreateTaskQueuesItsFirstMessage: a sent task's start or ask is
// queued once, keyed by the new task's Gordon id; a task saved for later
// queues nothing; the action is not applied before it is queued.
func TestCreateTaskQueuesItsFirstMessage(t *testing.T) {
	for _, c := range []struct {
		then, message, description, body, synthetic string
	}{
		{route.ThenStart, "", "<p>Do it.</p>", `{"key":"gordon-new-task","task":5000,"command":"start","agent":"claude-opus"}`, store.SyntheticNewTask},
		{route.ThenStart, "", "", `{"key":"gordon-new-task","task":5000,"command":"start","agent":"claude-opus"}`, store.SyntheticNewTask},
		{route.ThenAsk, "why?", "<p>Do it.</p>", `{"key":"gordon-new-task","task":5000,"command":"ask","text":"why?"}`, store.SyntheticNewTask},
		{route.ThenAsk, "Fix the parser", "", `{"key":"gordon-new-task","task":5000,"command":"ask","text":"Fix the parser"}`, store.SyntheticNewTaskTitleOnly},
		{"", "", "<p>Do it.</p>", "", ""},
	} {
		t.Run(c.then, func(t *testing.T) {
			_, ex, _, starts := typedWorld(t)
			spec := typedSpec()
			spec.Then, spec.Message, spec.Description = c.then, c.message, c.description
			a := specAction(t, spec)
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if c.body == "" {
				if len(starts.queued) != 0 {
					t.Fatalf("queued %v, want nothing", starts.keys())
				}
				return
			}
			if len(starts.queued) != 1 || string(starts.queued[0].Body) != c.body ||
				starts.queued[0].Headers[store.SyntheticHeader] != c.synthetic ||
				starts.queued[0].DeliveryKey != "command/task/5000/gordon-new-task" {
				t.Fatalf("queued %+v, want %s", starts.queued, c.body)
			}
			starts.queued = nil
			if applied, err := ex.Recover(ctx, a); err != nil || applied {
				t.Fatalf("Recover without the message = %v, %v; want not applied", applied, err)
			}
		})
	}
}

// TestCreateTaskResumesAfterALostStep: a create whose relations, or
// first message, were lost is finished by the retry without a second
// task.
func TestCreateTaskResumesAfterALostStep(t *testing.T) {
	_, ex, g, starts := typedWorld(t)
	spec := typedSpec()
	spec.Then = route.ThenStart
	a := specAction(t, spec)
	starts.fail = errors.New("inbox down")
	if err := ex.Execute(ctx, a); !errors.Is(err, starts.fail) {
		t.Fatalf("first Execute = %v, want the inbox failure", err)
	}
	id := onlyCreated(t, g)
	if _, err := g.SetTaskRelation(ctx, id, store.RelationActionBlocked, 41, true); err != nil {
		t.Fatal(err)
	}
	starts.fail = nil
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover with a relation lost = %v, %v; want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if has, _ := g.HasTaskRelation(ctx, id, store.RelationActionBlocked, 41); !has || len(g.ids()) != 1 || len(starts.queued) != 1 {
		t.Fatalf("blocked %v, %d tasks, %d queued; want related again, one task, its start", has, len(g.ids()),
			len(starts.queued))
	}
}

// TestCreateTaskCreatesNothingForAMissingRelation: a related task that
// does not exist creates nothing, for good.
func TestCreateTaskCreatesNothingForAMissingRelation(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	spec := typedSpec()
	spec.Relations = append(spec.Relations, route.NewTaskRelation{Kind: "related", Other: 99})
	if err := ex.Execute(ctx, specAction(t, spec)); !outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want a permanent failure", err)
	}
	if len(g.ids()) != 0 {
		t.Fatalf("%d tasks created, want none", len(g.ids()))
	}
}

// TestCreateTaskLeavesADoneTaskAlone: a task closed between attempts is
// neither related nor sent its first message, and counts as applied.
func TestCreateTaskLeavesADoneTaskAlone(t *testing.T) {
	_, ex, g, starts := typedWorld(t)
	spec := typedSpec()
	spec.Then = route.ThenStart
	a := specAction(t, spec)
	id := g.add(gordonTask{createKey: "task:3/" + newTaskCmdKey, row: store.TaskRow{Project: "hollingsworth",
		Title: "Fix the parser", Status: store.StatusDone}})
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if gt, _, _ := g.GordonTaskByID(ctx, id); len(gt.Relations) != 0 || len(starts.queued) != 0 {
		t.Fatalf("relations %+v, queued %v; want none", gt.Relations, starts.keys())
	}
}

// TestCreateTaskNeedsGordonAndItsQueue: without Gordon's task store a
// create fails for good, as does a sent one without its queue.
func TestCreateTaskNeedsGordonAndItsQueue(t *testing.T) {
	_, ex, _, _ := typedWorld(t)
	ex.Gordon = nil
	a := specAction(t, typedSpec())
	if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
		t.Fatalf("Execute without Gordon = %v, want permanent", err)
	}
	if _, err := ex.Recover(ctx, a); !outcome.IsPermanent(err) {
		t.Fatalf("Recover without Gordon = %v, want permanent", err)
	}
	_, ex, _, _ = typedWorld(t)
	ex.Starts = nil
	spec := typedSpec()
	spec.Then = route.ThenStart
	if err := ex.Execute(ctx, specAction(t, spec)); !outcome.IsPermanent(err) {
		t.Fatalf("Execute without a queue = %v, want permanent", err)
	}
}

// TestCreateTaskRefusesABadAction: an action without a project target,
// a key or a title fails for good.
func TestCreateTaskRefusesABadAction(t *testing.T) {
	_, ex, _, _ := typedWorld(t)
	a := specAction(t, typedSpec())
	a.Target = action.Task(3)
	if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
		t.Fatalf("task target: %v", err)
	}
	a.Target = action.Target("task/comment/9")
	if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
		t.Fatalf("comment target: %v", err)
	}
	a = specAction(t, route.NewTaskSpec{Title: " "})
	if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) {
		t.Fatalf("no title: %v", err)
	}
}

// TestCreateTaskRefusesAnUnknownFirstMessage: a create-task whose then
// is neither start nor ask fails for good, on Execute and on Recover, and
// queues nothing.
func TestCreateTaskRefusesAnUnknownFirstMessage(t *testing.T) {
	_, ex, _, starts := typedWorld(t)
	spec := typedSpec()
	spec.Then = "later"
	a := specAction(t, spec)
	want := `create-task then "later"`
	if err := ex.Execute(ctx, a); !outcome.IsPermanent(err) || !strings.Contains(err.Error(), want) {
		t.Fatalf("Execute = %v, want the permanent %s", err, want)
	}
	if _, err := ex.Recover(ctx, a); !outcome.IsPermanent(err) || !strings.Contains(err.Error(), want) {
		t.Fatalf("Recover = %v, want the permanent %s", err, want)
	}
	if len(starts.queued) != 0 {
		t.Fatalf("queued %v, want nothing", starts.keys())
	}
}

// TestNewTaskCreateKey names the project and the command key.
func TestNewTaskCreateKey(t *testing.T) {
	if got := NewTaskCreateKey(3, "web-k1"); got != "task:3/web-k1" {
		t.Fatalf("create key %q", got)
	}
}

// TestNewTaskCreateKeyNamesItsFiler: the create key of a task an agent
// of task 7 filed is the one store.FiledByAgentsOf recognises as task
// 7's, and no other task's (a run's start_task relies on it).
func TestNewTaskCreateKeyNamesItsFiler(t *testing.T) {
	key := NewTaskCreateKey(3, store.AgentFiledTaskKey("create_task", 7, "r1"))
	if !store.FiledByAgentsOf(key, "create_task", 7) || store.FiledByAgentsOf(key, "create_task", 8) {
		t.Fatalf("create key %q: filer 7 %v, filer 8 %v", key, store.FiledByAgentsOf(key, "create_task", 7),
			store.FiledByAgentsOf(key, "create_task", 8))
	}
}
