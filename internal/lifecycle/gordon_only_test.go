package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// onlyWorld is the board with Vikunja task 5 of project 3, and a
// Gordon-only task of project gordon (Vikunja 3) with the agent
// claude-opus, both with rows; the executor writes Gordon's.
func onlyWorld(t *testing.T) (*fakeVikunja, *Executor, *fakeGordon, *fakeStarts, int64) {
	t.Helper()
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3, Title: "Vikunja's"})
	g, starts := newGordon(), &fakeStarts{}
	g.vikunja[5] = store.StatusRunning
	id := g.add(gordonTask{createKey: "task:3/k", desc: "<p>D</p>", row: store.TaskRow{Project: "gordon",
		Title: "Gordon's", Agent: "claude-opus"}})
	return f, withGordon(executor(f, nil), g, starts), g, starts, id
}

// updateKey is the delivery key of the update a's write on task id
// stands for.
func updateKey(t *testing.T, id int64, a action.Action) string {
	t.Helper()
	d, err := store.TaskUpdate(id, 3, event.Synthetic{Requeue: a.Key})
	if err != nil {
		t.Fatal(err)
	}
	return d.DeliveryKey
}

// announced fails t unless a's write on the Gordon-only task id is
// recovered as applied and has queued the task's update.
func announced(t *testing.T, ex *Executor, starts *fakeStarts, id int64, a action.Action) {
	t.Helper()
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("%s: Recover = %v, %v; want applied", a.Kind, applied, err)
	}
	if !slices.Contains(starts.keys(), updateKey(t, id, a)) {
		t.Fatalf("%s: queued %v, want its update", a.Kind, starts.keys())
	}
}

// TestTaskReadsAGordonOnlyTaskFromGordon: the executor reads a
// Gordon-only task from its row, its labels by title with their
// creators, its agent its one assignee, no bucket, the configured
// project's Vikunja id; a task Vikunja holds reads from Vikunja with its
// relations to Gordon-only tasks added.
func TestTaskReadsAGordonOnlyTaskFromGordon(t *testing.T) {
	_, ex, g, _, id := onlyWorld(t)
	if err := g.SetTaskLabel(ctx, id, "auto-merge", "eric", true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := g.SetKeyedRelation(ctx, id, store.VikunjaParentTask, 5, false); err != nil {
		t.Fatal(err)
	}
	got, err := ex.task(ctx, id)
	want := Task{ID: id, ProjectID: 3, Title: "Gordon's", Description: "<p>D</p>", Index: id,
		Labels: []Label{{Title: "auto-merge", CreatedBy: User{Username: "eric"}}}, Assignees: []User{{Username: "claude-opus"}},
		Buckets: []Bucket{}, RelatedTasks: map[string][]Related{store.VikunjaParentTask: {{ID: 5, Index: 5}}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v, %v\nwant %+v", got, err, want)
	}
	parent, err := ex.task(ctx, 5)
	wantSub := []Related{{ID: id, Title: "Gordon's", Index: id}}
	if err != nil || parent.Title != "Vikunja's" || !reflect.DeepEqual(parent.RelatedTasks[store.VikunjaSubtask], wantSub) {
		t.Fatalf("parent %+v, %v; want Vikunja's with subtask %+v", parent, err, wantSub)
	}
	g.vikunja = map[int64]store.TaskStatus{}
	g.tasks[id].createKey = PushCreateKey("r", "abc")
	if got, _ := ex.task(ctx, id); got.CreatedBy.Username != gordon {
		t.Fatalf("a push task's creator %q, want Gordon's user", got.CreatedBy.Username)
	}
	down := errors.New("db down")
	g.fail = down
	if _, err := ex.task(ctx, 5); !errors.Is(err, down) {
		t.Fatalf("failed read: %v", err)
	}
}

// TestLabelsOnAGordonOnlyTask: an add-label puts the label on in Gordon,
// a trusted one as its trusted creator made it, a remove-label takes it
// off, and a won't-do label then a mark-done close the task won't do;
// nothing is written to Vikunja, and each write queues the task's update
// once, without which it is not recovered as applied.
func TestLabelsOnAGordonOnlyTask(t *testing.T) {
	f, ex, g, starts, id := onlyWorld(t)
	target := action.VikunjaTask(id)
	add := action.New(action.AddLabel, target, "chain")
	trusted := action.New(action.AddLabel, target, "auto-merge")
	trusted.Detail = route.DetailTrusted
	remove := action.New(action.RemoveLabel, target, "chain")
	wontDo := action.New(action.AddLabel, target, route.WontDoLabel)
	done := action.New(action.MarkDone, target, "")
	for _, a := range []action.Action{add, trusted, remove, wontDo, done} {
		if applied, err := ex.Recover(ctx, a); err != nil || applied {
			t.Fatalf("%s %s: Recover before = %v, %v", a.Kind, a.Value, applied, err)
		}
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatalf("%s %s: %v", a.Kind, a.Value, err)
		}
		if applied, err := ex.Recover(ctx, a); err != nil || !applied {
			t.Fatalf("%s %s: Recover after = %v, %v", a.Kind, a.Value, applied, err)
		}
		if !slices.Contains(starts.keys(), updateKey(t, id, a)) {
			t.Fatalf("%s %s: queued %v, want its update", a.Kind, a.Value, starts.keys())
		}
	}
	got := g.get(id)
	want := []store.TaskLabel{{Title: route.WontDoLabel, CreatedBy: gordon}, {Title: "auto-merge", CreatedBy: "eric"}}
	if !reflect.DeepEqual(got.labels, want) || got.row.Status != store.StatusWontDo {
		t.Fatalf("labels %+v, status %s; want %+v, won't do", got.labels, got.row.Status, want)
	}
	if len(f.writes) != 0 || len(starts.queued) != 5 {
		t.Fatalf("Vikunja writes %v, %d updates; want none, 5", f.writes, len(starts.queued))
	}
	if err := ex.Execute(ctx, add); err != nil || len(starts.queued) != 5 {
		t.Fatalf("repeat: %v, %d updates; want its update queued once", err, len(starts.queued))
	}
}

// TestAutoMergeFlagOfAGordonOnlyTask: the row's auto-merge flag follows
// the auto-merge label as its trusted creator made it: an untrusted one
// leaves it off, the trusted add sets it, the removal clears it; any
// other label leaves it alone.
func TestAutoMergeFlagOfAGordonOnlyTask(t *testing.T) {
	_, ex, g, _, id := onlyWorld(t)
	target := action.VikunjaTask(id)
	untrusted := action.New(action.AddLabel, target, "auto-merge")
	trusted := untrusted
	trusted.Key += ":trusted"
	trusted.Detail = route.DetailTrusted
	other := action.New(action.AddLabel, target, "chain")
	for _, c := range []struct {
		a    action.Action
		want bool
	}{{untrusted, false}, {trusted, true}, {other, true},
		{action.New(action.RemoveLabel, target, "auto-merge"), false}} {
		if err := ex.Execute(ctx, c.a); err != nil {
			t.Fatal(err)
		}
		if got := g.get(id).row.AutoMerge; got != c.want {
			t.Fatalf("%s %s %s: auto-merge %v, want %v", c.a.Kind, c.a.Value, c.a.Detail, got, c.want)
		}
	}
	down := errors.New("db down")
	g.fail = down
	if err := ex.putLabel(ctx, id, "auto-merge", "", true); !errors.Is(err, down) {
		t.Fatalf("failed write: %v", err)
	}
}

// TestFailedAutoMergeSyncOfAGordonOnlyTask: a failed sync of the
// auto-merge flag fails the label write, the label itself written and
// the flag left as the last sync made it; the write is then not
// recovered as applied, and its retry through Execute syncs the flag.
func TestFailedAutoMergeSyncOfAGordonOnlyTask(t *testing.T) {
	_, ex, g, _, id := onlyWorld(t)
	creator := ex.Policy.AutoMergeLabelCreator
	if err := ex.putLabel(ctx, id, "auto-merge", creator, true); err != nil || !g.get(id).row.AutoMerge {
		t.Fatalf("trusted add = %v, auto-merge %v; want the flag on", err, g.get(id).row.AutoMerge)
	}
	down := errors.New("db down")
	g.failSync = down
	remove := action.New(action.RemoveLabel, action.VikunjaTask(id), "auto-merge")
	if err := ex.Execute(ctx, remove); !errors.Is(err, down) {
		t.Fatalf("removal = %v, want %v", err, down)
	}
	if got := g.get(id); len(got.labels) != 0 || !got.row.AutoMerge {
		t.Fatalf("labels %+v, auto-merge %v; want the label gone, the flag still on", got.labels, got.row.AutoMerge)
	}
	if err := ex.putLabel(ctx, id, "chain", "", true); err != nil {
		t.Fatalf("another label's write syncs nothing: %v", err)
	}
	retried(t, ex, g, remove, down, false)
}

// TestFailedTrustedAddSyncOfAGordonOnlyTask: a trusted add of the
// auto-merge label whose flag sync failed leaves the flag off and is
// not recovered as applied until its retry syncs the flag on.
func TestFailedTrustedAddSyncOfAGordonOnlyTask(t *testing.T) {
	_, ex, g, _, id := onlyWorld(t)
	down := errors.New("db down")
	g.failSync = down
	add := action.New(action.AddLabel, action.VikunjaTask(id), "auto-merge")
	add.Detail = route.DetailTrusted
	if err := ex.Execute(ctx, add); !errors.Is(err, down) {
		t.Fatalf("trusted add = %v, want %v", err, down)
	}
	if got := g.get(id); len(got.labels) != 1 || got.row.AutoMerge {
		t.Fatalf("labels %+v, auto-merge %v; want the label on, the flag still off", got.labels, got.row.AutoMerge)
	}
	retried(t, ex, g, add, down, true)
}

// TestFailedSyncLabelSyncOfAGordonOnlyTask: a sync-label whose flag sync
// failed after it took the parent's label off is not recovered as
// applied until its retry syncs the flag off.
func TestFailedSyncLabelSyncOfAGordonOnlyTask(t *testing.T) {
	f, ex, g, _, id := onlyWorld(t)
	if err := ex.putLabel(ctx, id, "auto-merge", ex.Policy.AutoMergeLabelCreator, true); err != nil {
		t.Fatal(err)
	}
	f.put(Task{ID: 5, ProjectID: 3})
	sync := action.New(action.SyncLabel, action.VikunjaTask(id), "auto-merge")
	sync.Detail = "5"
	down := errors.New("db down")
	g.failSync = down
	if err := ex.Execute(ctx, sync); !errors.Is(err, down) {
		t.Fatalf("sync = %v, want %v", err, down)
	}
	if got := g.get(id); len(got.labels) != 0 || !got.row.AutoMerge {
		t.Fatalf("labels %+v, auto-merge %v; want the label gone, the flag still on", got.labels, got.row.AutoMerge)
	}
	retried(t, ex, g, sync, down, false)
}

// retried fails t unless a, whose flag sync failed with down, is not
// recovered as applied, its retry fails again while the sync does, and
// once the sync works its retry leaves the flag want and a applied.
func retried(t *testing.T, ex *Executor, g *fakeGordon, a action.Action, down error, want bool) {
	t.Helper()
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied while the flag is stale", applied, err)
	}
	if err := ex.Execute(ctx, a); !errors.Is(err, down) {
		t.Fatalf("retry while the sync fails = %v, want %v", err, down)
	}
	g.failSync = nil
	if err := ex.Execute(ctx, a); err != nil || g.get(mustTask(a)).row.AutoMerge != want {
		t.Fatalf("retry = %v, auto-merge %v; want the flag %v", err, g.get(mustTask(a)).row.AutoMerge, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after the retry = %v, %v; want applied", applied, err)
	}
}

// TestTrustedLabelOverAnUntrustedOne: a trusted add-label on a
// Gordon-only task carrying an untrusted label of its title makes it the
// trusted creator's, and is recovered as applied.
func TestTrustedLabelOverAnUntrustedOne(t *testing.T) {
	_, ex, g, starts, id := onlyWorld(t)
	if err := g.SetTaskLabel(ctx, id, "auto-merge", "mallory", true, false); err != nil {
		t.Fatal(err)
	}
	trusted := action.New(action.AddLabel, action.VikunjaTask(id), "auto-merge")
	trusted.Detail = route.DetailTrusted
	if applied, err := ex.Recover(ctx, trusted); err != nil || applied {
		t.Fatalf("Recover before = %v, %v; want not applied: mallory's label is not the trusted one", applied, err)
	}
	if err := ex.Execute(ctx, trusted); err != nil {
		t.Fatal(err)
	}
	if want := []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}}; !reflect.DeepEqual(g.get(id).labels, want) {
		t.Fatalf("labels %+v, want %+v", g.get(id).labels, want)
	}
	announced(t, ex, starts, id, trusted)
}

// TestAgentsOfAGordonOnlyTask: an assign, an assign-if-unassigned and a
// set-agent write the Gordon-only task's agent, never Vikunja, and each
// queues the task's update.
func TestAgentsOfAGordonOnlyTask(t *testing.T) {
	f, ex, g, starts, id := onlyWorld(t)
	rows := taskAgents{}
	ex.TaskAgents = rows
	g.tasks[id].row.Agent = ""
	target := action.VikunjaTask(id)
	ifUnassigned := action.New(action.AssignIfUnassigned, target, "claude-opus")
	ifUnassigned.Detail = "3"
	for _, c := range []struct {
		a    action.Action
		want string
	}{
		{ifUnassigned, "claude-opus"},
		{action.New(action.Assign, target, "gpt-sol"), "claude-opus"},
	} {
		if err := ex.Execute(ctx, c.a); err != nil {
			t.Fatalf("%s: %v", c.a.Kind, err)
		}
		if got := g.get(id).row.Agent; got != c.want {
			t.Fatalf("%s: agent %q, want %q", c.a.Kind, got, c.want)
		}
	}
	announced(t, ex, starts, id, ifUnassigned)
	g.tasks[id].row.Agent = ""
	assign := action.New(action.Assign, target, "gpt-sol")
	assign.Key += ":again"
	if err := ex.Execute(ctx, assign); err != nil || g.get(id).row.Agent != "gpt-sol" {
		t.Fatalf("assign to an unassigned task: %v, agent %q", err, g.get(id).row.Agent)
	}
	announced(t, ex, starts, id, assign)
	rows[id] = "gpt-sol"
	setAgent := action.New(action.SetAgent, target, "claude-opus")
	if err := ex.Execute(ctx, setAgent); err != nil || rows[id] != "claude-opus" {
		t.Fatalf("set-agent: %v, row %q", err, rows[id])
	}
	g.tasks[id].row.Agent = rows[id] // one row in the store: the agent the task reads
	announced(t, ex, starts, id, setAgent)
	if len(f.writes) != 0 {
		t.Fatalf("Vikunja writes %v, want none", f.writes)
	}
}

// TestBoardOfAGordonOnlyTask: a bucket move and a status projection have
// nothing to write on a Gordon-only task, and a move-task writes its
// row's project only and queues the task's update.
func TestBoardOfAGordonOnlyTask(t *testing.T) {
	f, ex, g, starts, id := onlyWorld(t)
	target := action.VikunjaTask(id)
	moves := &taskProjects{rows: map[int64]string{id: "gordon"}}
	ex.TaskMoves = movesInGordon{moves, g}
	ex.Projects = append(ex.Projects, ProjectRef{Name: "vigie", VikunjaID: 4})
	g.setStatus(id, store.StatusRunning)
	for _, a := range []action.Action{action.New(action.MoveBucket, target, "Doing"),
		action.New(action.ProjectStatus, target, string(store.StatusRunning))} {
		if applied, err := ex.Recover(ctx, a); err != nil || !applied {
			t.Fatalf("%s: Recover = %v, %v; want applied", a.Kind, applied, err)
		}
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatalf("%s: %v", a.Kind, err)
		}
	}
	move := action.New(action.MoveTask, target, "4")
	move.Detail = "vigie"
	if err := ex.Execute(ctx, move); err != nil || moves.rows[id] != "vigie" {
		t.Fatalf("move-task: %v, rows %v", err, moves.rows)
	}
	if applied, err := ex.Recover(ctx, move); err != nil || !applied {
		t.Fatalf("move-task: Recover = %v, %v; want applied", applied, err)
	}
	// The update names the task's new project, as Vikunja's would.
	d, err := store.TaskUpdate(id, 4, event.Synthetic{Requeue: move.Key})
	if err != nil || !slices.Contains(starts.keys(), d.DeliveryKey) {
		t.Fatalf("move-task: queued %v, want its update in project 4 (%v)", starts.keys(), err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("Vikunja writes %v, want none", f.writes)
	}
}

// movesInGordon writes a move's project on the Gordon-only task's row
// too, as the store's one row holds what both read.
type movesInGordon struct {
	*taskProjects
	g *fakeGordon
}

func (m movesInGordon) WithMoveTask(ctx context.Context, target, key string, id int64, project string,
	move func(context.Context) error) (bool, error) {
	done, err := m.taskProjects.WithMoveTask(ctx, target, key, id, project, move)
	if err == nil {
		defer m.g.lock()()
		m.g.tasks[id].row.Project = project
	}
	return done, err
}

// TestRelationsWithAGordonOnlyTask: a set-relation between a task
// Vikunja holds and a Gordon-only one, from either side, is written in
// Gordon alone, and queues the Gordon-only task's update only.
func TestRelationsWithAGordonOnlyTask(t *testing.T) {
	f, ex, g, starts, id := onlyWorld(t)
	for _, a := range []action.Action{
		action.New(action.SetRelation, action.VikunjaTask(5), route.RelationValue(store.VikunjaSubtask, id)),
		action.New(action.SetRelation, action.VikunjaTask(id), route.RelationValue(store.VikunjaBlocked, 5)),
	} {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
		if applied, err := ex.Recover(ctx, a); err != nil || !applied {
			t.Fatalf("Recover = %v, %v; want applied", applied, err)
		}
	}
	gt, _, _ := g.GordonTaskByKey(ctx, id)
	want := []store.KeyedRelated{{Kind: store.RelatedBlockedBy, Key: 5, GordonID: 5}, {Kind: store.RelatedParent, Key: 5, GordonID: 5}}
	if !reflect.DeepEqual(gt.Relations, want) || len(f.writes) != 0 || len(starts.queued) != 2 {
		t.Fatalf("relations %+v, Vikunja writes %v, %d updates; want %+v, none, 2", gt.Relations, f.writes,
			len(starts.queued), want)
	}
	remove := action.New(action.SetRelation, action.VikunjaTask(5), route.RelationValue(store.VikunjaSubtask, id))
	remove.Key += ":" + route.DetailRemove
	remove.Detail = route.DetailRemove
	if err := ex.Execute(ctx, remove); err != nil {
		t.Fatal(err)
	}
	if has, _ := g.HasKeyedRelation(ctx, 5, store.VikunjaSubtask, id); has {
		t.Fatal("the removed relation is still there")
	}
}

// TestSyncLabelOnAGordonOnlyTask: a Gordon-only subtask takes its
// parent's trusted auto-merge label, and loses it with the parent's,
// each sync queueing the task's update.
func TestSyncLabelOnAGordonOnlyTask(t *testing.T) {
	f, ex, g, starts, id := onlyWorld(t)
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{ID: 5, Title: "auto-merge", CreatedBy: User{Username: "eric"}}}})
	sync := action.New(action.SyncLabel, action.VikunjaTask(id), "auto-merge")
	sync.Detail = "5"
	if err := g.SetTaskLabel(ctx, id, "auto-merge", "mallory", true, false); err != nil {
		t.Fatal(err)
	}
	if applied, err := ex.Recover(ctx, sync); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied: mallory's label is not the trusted one", applied, err)
	}
	if err := ex.Execute(ctx, sync); err != nil {
		t.Fatal(err)
	}
	if want := []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}}; !reflect.DeepEqual(g.get(id).labels, want) {
		t.Fatalf("labels %+v, want %+v", g.get(id).labels, want)
	}
	announced(t, ex, starts, id, sync)
	f.put(Task{ID: 5, ProjectID: 3})
	off := sync
	off.Key += ":off"
	if err := ex.Execute(ctx, off); err != nil || len(g.get(id).labels) != 0 {
		t.Fatalf("parent without it: %v, labels %+v; want none", err, g.get(id).labels)
	}
	announced(t, ex, starts, id, off)
	bad := sync
	bad.Detail = "x"
	if err := ex.Execute(ctx, bad); !worker.IsPermanent(err) {
		t.Fatalf("bad source: %v", err)
	}
}

// TestSyncLabelFromAGordonOnlyTask: a Vikunja subtask of a Gordon-only
// parent takes the trusted label of that title from Vikunja.
func TestSyncLabelFromAGordonOnlyTask(t *testing.T) {
	f, ex, g, _, id := onlyWorld(t)
	if err := g.SetTaskLabel(ctx, id, "auto-merge", "eric", true, false); err != nil {
		t.Fatal(err)
	}
	sync := action.New(action.SyncLabel, action.VikunjaTask(5), "auto-merge")
	sync.Detail = strconv.FormatInt(id, 10)
	if err := ex.Execute(ctx, sync); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5).Labels; len(got) != 1 || got[0].ID != 5 {
		t.Fatalf("labels %+v, want eric's auto-merge (5)", got)
	}
}

// TestUpdatesOfGordonOnlyTasks: a write on a task Vikunja holds queues
// no update; on a Gordon-only one it needs the queue, and a failed
// Gordon read fails the action.
func TestUpdatesOfGordonOnlyTasks(t *testing.T) {
	_, ex, g, starts, id := onlyWorld(t)
	if err := ex.Execute(ctx, action.New(action.AddLabel, action.VikunjaTask(5), "chain")); err != nil {
		t.Fatal(err)
	}
	if len(starts.queued) != 0 {
		t.Fatalf("queued %v for a Vikunja task", starts.keys())
	}
	ex.Starts = nil
	a := action.New(action.AddLabel, action.VikunjaTask(id), "chain")
	if err := ex.Execute(ctx, a); !errors.Is(err, errNoAnnounceQueue) || !worker.IsPermanent(err) {
		t.Fatalf("no queue: %v", err)
	}
	if _, err := ex.Recover(ctx, a); !errors.Is(err, errNoAnnounceQueue) {
		t.Fatalf("Recover without a queue: %v", err)
	}
	ex.Starts = starts
	down := errors.New("db down")
	g.fail = down
	if err := ex.Execute(ctx, a); !errors.Is(err, down) {
		t.Fatalf("Gordon down: %v", err)
	}
	g.fail = nil
	starts.fail = down
	if _, err := ex.Recover(ctx, a); !errors.Is(err, down) {
		t.Fatalf("queue down: %v", err)
	}
}
