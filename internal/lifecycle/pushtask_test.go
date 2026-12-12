package lifecycle

import (
	"errors"
	"maps"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const (
	pushSHA   = "4f2a9c1e0b7d3a5c8e6f1a2b3c4d5e6f7a8b9c0d"
	pushOther = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	// syncLabel is the rule's label.
	syncLabel = "sync"
)

func pushRule() profile.PushTask {
	return profile.PushTask{Name: "agentshared", Repository: "sperano/hollingsworth", Branch: "main",
		Paths: []string{"helm/kelos/agentshared/**"}, ProjectID: 3, Title: "Sync agentshared {short_sha}",
		Description: "<p>Run the sync.</p>", Labels: []string{syncLabel, route.LocalLabel}, Agent: "claude-opus"}
}

// pushWorld is an executor of the rule creating in Gordon, with an empty
// start queue.
func pushWorld(t *testing.T) (*fakeVikunja, *Executor, *fakeGordon, *fakeStarts) {
	t.Helper()
	f := newFake(t)
	g, starts := newGordon(), &fakeStarts{}
	ex := withGordon(executor(f, nil), g, starts)
	ex.PushTasks = []profile.PushTask{pushRule()}
	return f, ex, g, starts
}

// pushOf is a Gordon-only task the rule created for sha.
func pushOf(sha string, status store.TaskStatus) gordonTask {
	return gordonTask{createKey: PushCreateKey("agentshared", sha), desc: pushtask.Description(pushRule(), sha),
		row: store.TaskRow{Project: "gordon", Status: status}}
}

// TestCreatePushTask: the task is created in Gordon as titled and
// described (with its mark), labelled as Gordon's user made the rule's
// labels, its agent the rule's, and its start command queued with that
// agent as Gordon's own synthetic command; nothing is written to Vikunja.
func TestCreatePushTask(t *testing.T) {
	f, ex, g, starts := pushWorld(t)
	a := action.PushTask(3, "agentshared", pushSHA)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	wantDesc := "<p>Run the sync.</p>\n<p>Created by Gordon for a push to <code>sperano/hollingsworth</code> <code>main</code> at <code>" +
		pushSHA + "</code>.</p>\n<p><code>gordon:push-task=agentshared@" + pushSHA + "</code></p>"
	want := gordonTask{createKey: "push-task:agentshared/" + pushSHA, desc: wantDesc, row: store.TaskRow{Key: id,
		Project: "gordon", Title: "Sync agentshared 4f2a9c1", Status: store.StatusBacklog, Mode: store.ModeDo,
		Agent: "claude-opus", Local: true},
		labels: []store.TaskLabel{{Title: syncLabel, CreatedBy: gordon}, {Title: route.LocalLabel, CreatedBy: gordon}}}
	if got := g.get(id); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	wantBody := `{"key":"gordon-push-task","task":5000,"command":"start","agent":"claude-opus"}`
	if len(starts.queued) != 1 || starts.queued[0].Source != event.SourceCommand || string(starts.queued[0].Body) != wantBody ||
		!maps.Equal(starts.queued[0].Headers, map[string]string{store.SyntheticHeader: store.SyntheticStart}) {
		t.Fatalf("queued %+v, want the start command %s", starts.queued, wantBody)
	}
	if len(f.writes) != 0 {
		t.Fatalf("Vikunja writes %v, want none", f.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestCreatePushTaskDedupe: an undone task of the rule for another
// commit, Gordon's or one Vikunja holds that Gordon's user created,
// takes the push: nothing is created and the action is applied; a done
// one, or one Vikunja holds with a mark pasted by another user, does
// not, and a pasted one newer than Gordon's does not hide it.
func TestCreatePushTaskDedupe(t *testing.T) {
	open := legacyTask{project: "gordon", desc: pushtask.Description(pushRule(), pushOther)}
	for name, c := range map[string]struct {
		setup  func(*fakeVikunja, *fakeGordon)
		create bool
	}{
		"Gordon's open": {func(_ *fakeVikunja, g *fakeGordon) { g.add(pushOf(pushOther, store.StatusRunning)) }, false},
		"Vikunja's open": {func(f *fakeVikunja, g *fakeGordon) {
			legacyAt(f, g, 2300, gordon, open)
		}, false},
		"Vikunja's open, pasted by another user": {func(f *fakeVikunja, g *fakeGordon) {
			legacyAt(f, g, 2300, "alice", open)
		}, true},
		"Vikunja's open under a newer pasted one": {func(f *fakeVikunja, g *fakeGordon) {
			legacyAt(f, g, 2300, gordon, open)
			legacyAt(f, g, 2301, "alice", legacyTask{project: "gordon", desc: pushtask.Description(pushRule(), pushSHA)})
		}, false},
		"Gordon's done": {func(_ *fakeVikunja, g *fakeGordon) { g.add(pushOf(pushOther, store.StatusDone)) }, true},
		"another project's": {func(f *fakeVikunja, g *fakeGordon) {
			legacyAt(f, g, 2300, gordon, legacyTask{project: "other", desc: open.desc})
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f, ex, g, starts := pushWorld(t)
			c.setup(f, g)
			before := len(g.ids())
			a := action.PushTask(3, "agentshared", pushSHA)
			if applied, err := ex.Recover(ctx, a); err != nil || applied == c.create {
				t.Fatalf("Recover = %v, %v; want applied %v", applied, err, !c.create)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if created := len(g.ids()) - before; created != map[bool]int{true: 1}[c.create] ||
				len(starts.queued) != created {
				t.Fatalf("created %d, queued %d; want a task %v", created, len(starts.queued), c.create)
			}
		})
	}
}

// TestCreatePushTaskLegacyRead: a failed Vikunja read of a task Vikunja
// holds carrying the rule's mark creates nothing and is retried; one
// Vikunja no longer has counts for nothing.
func TestCreatePushTaskLegacyRead(t *testing.T) {
	f, ex, g, starts := pushWorld(t)
	legacyAt(f, g, 2300, gordon, legacyTask{project: "gordon", desc: pushtask.Description(pushRule(), pushOther)})
	f.refuse["GET /tasks/2300"] = true
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := ex.Execute(ctx, a); err == nil || worker.IsPermanent(err) || len(g.ids()) != 0 || len(starts.queued) != 0 {
		t.Fatalf("Execute = %v, %d tasks, queued %d; want a retryable failure creating nothing", err, len(g.ids()),
			len(starts.queued))
	}
	delete(f.refuse, "GET /tasks/2300")
	f.mu.Lock()
	delete(f.tasks, 2300)
	f.mu.Unlock()
	if err := ex.Execute(ctx, a); err != nil || len(g.ids()) != 1 || len(starts.queued) != 1 {
		t.Fatalf("Execute = %v, %d tasks, queued %d; want the commit's task", err, len(g.ids()), len(starts.queued))
	}
}

// legacyAt is a task Vikunja holds, created by creator, that Gordon's
// rows know of as l.
func legacyAt(f *fakeVikunja, g *fakeGordon, key int64, creator string, l legacyTask) {
	f.put(Task{ID: key, ProjectID: 3, Description: l.desc, Done: l.closed, CreatedBy: User{Username: creator}})
	g.legacy[key] = l
}

// TestCreatePushTaskFinishesTheCommitsTask: the commit's task found again
// (a retry) is not created twice: an idle one gets its start queued, a
// started or done one is left alone and applied.
func TestCreatePushTaskFinishesTheCommitsTask(t *testing.T) {
	for _, c := range []struct {
		status store.TaskStatus
		start  bool
	}{{store.StatusBacklog, true}, {store.StatusRunning, false}, {store.StatusWaitingOnYou, false}, {store.StatusDone, false}} {
		_, ex, g, starts := pushWorld(t)
		g.add(pushOf(pushSHA, c.status))
		a := action.PushTask(3, "agentshared", pushSHA)
		if applied, err := ex.Recover(ctx, a); err != nil || applied == c.start {
			t.Fatalf("%s: Recover = %v, %v; want applied %v", c.status, applied, err, !c.start)
		}
		if err := ex.Execute(ctx, a); err != nil || len(g.ids()) != 1 || (len(starts.queued) == 1) != c.start {
			t.Fatalf("%s: Execute = %v, %d tasks, queued %v; want one task, start %v", c.status, err, len(g.ids()),
				starts.keys(), c.start)
		}
	}
}

// TestCreatePushTaskRefusals: an action of no rule, of a rule of another
// project, on no project, and an executor without Gordon's rows, its
// store or its start queue, fail for good, creating nothing.
func TestCreatePushTaskRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		a    action.Action
		edit func(*Executor)
	}{
		"no rule":       {action.PushTask(3, "other", pushSHA), nil},
		"other project": {action.PushTask(4, "agentshared", pushSHA), nil},
		"task target": {func() action.Action {
			a := action.PushTask(3, "agentshared", pushSHA)
			a.Target = action.VikunjaTask(3)
			return a
		}(), nil},
		"no rows":   {action.PushTask(3, "agentshared", pushSHA), func(ex *Executor) { ex.PushRows = nil }},
		"no store":  {action.PushTask(3, "agentshared", pushSHA), func(ex *Executor) { ex.Gordon = nil }},
		"no starts": {action.PushTask(3, "agentshared", pushSHA), func(ex *Executor) { ex.Starts = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			_, ex, g, _ := pushWorld(t)
			if c.edit != nil {
				c.edit(ex)
			}
			if err := ex.Execute(ctx, c.a); !worker.IsPermanent(err) {
				t.Fatalf("Execute = %v, want a permanent failure", err)
			}
			if len(g.ids()) != 0 {
				t.Fatalf("%d tasks created, want none", len(g.ids()))
			}
		})
	}
}

// TestCreatePushTaskReadFails: a failed read of the rule's tasks creates
// nothing and is retried.
func TestCreatePushTaskReadFails(t *testing.T) {
	_, ex, g, _ := pushWorld(t)
	down := errors.New("db down")
	g.fail = down
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := ex.Execute(ctx, a); !errors.Is(err, down) || worker.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retryable read failure", err)
	}
	if _, err := ex.Recover(ctx, a); !errors.Is(err, down) {
		t.Fatalf("Recover = %v, want the read failure", err)
	}
}

// TestPushCreateKey names the rule and the commit.
func TestPushCreateKey(t *testing.T) {
	if got := PushCreateKey("docs", "abc"); got != "push-task:docs/abc" {
		t.Fatalf("create key %q", got)
	}
}
