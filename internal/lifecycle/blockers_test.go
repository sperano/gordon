package lifecycle

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// blockedTask is task 5 of project gordon, blocked by tasks 41, 42
// (done) and 43, and blocking task 60.
func blockedTask(done bool) Task {
	t := Task{ID: 5, ProjectID: 3, Done: done}
	t.RelatedTasks = map[string][]Related{
		"blocked":  {{ID: 41, Title: "First", Index: 3}, {ID: 42, Title: "Done one", Index: 4, Done: true}, {ID: 43, Title: "Last", Index: 5}},
		"blocking": {{ID: 60, Title: "Not a blocker", Index: 9}},
	}
	return t
}

// blockedWorld is an executor whose store holds t, its row in status.
func blockedWorld(t *testing.T, task Task, status store.TaskStatus) (*fake, *Executor) {
	t.Helper()
	f := newFake(t)
	f.put(task)
	if status != "" {
		f.g.setStatus(task.ID, status)
	}
	return f, executor(f, nil)
}

// TestBlockerWaitNotice: the notice lists the task's open blockers from
// its fresh read (a done blocker and the tasks it blocks left out) and is
// posted once per entry; the next entry's posts again.
func TestBlockerWaitNotice(t *testing.T) {
	f, ex := blockedWorld(t, blockedTask(false), store.StatusQueued)
	want := notice.Blocked{Web: "https://vikunja.example", DoingBucket: "Doing", Blockers: []event.Task{
		{ID: 41, Title: "First", Index: 3}, {ID: 43, Title: "Last", Index: 5}}}.Text()
	first := action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")
	for range 2 {
		if err := ex.Execute(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	if cs := f.posts(5); len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want one %q", cs, want)
	}
	second := action.Notice(action.VikunjaTask(5), notice.BlockerWait, "2")
	if err := ex.Execute(ctx, second); err != nil {
		t.Fatal(err)
	}
	if cs := f.posts(5); len(cs) != 2 || cs[1].Comment != want {
		t.Fatalf("comments after a second entry %+v", cs)
	}
}

// TestBlockerWaitNoticeSkips: a task whose row no longer waits
// (done, started, or cancelled back to the backlog), or with every blocker
// done by the time the notice runs gets none, and the action completes.
func TestBlockerWaitNoticeSkips(t *testing.T) {
	unblocked := blockedTask(false)
	unblocked.RelatedTasks["blocked"] = []Related{{ID: 41, Title: "First", Done: true}}
	cases := map[string]struct {
		task   Task
		status store.TaskStatus
	}{
		"done":          {blockedTask(true), store.StatusDone},
		"running":       {blockedTask(false), store.StatusRunning},
		"backlog":       {blockedTask(false), store.StatusBacklog},
		"blockers done": {unblocked, store.StatusQueued},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex := blockedWorld(t, c.task, c.status)
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); err != nil {
				t.Fatal(err)
			}
			if cs := f.posts(5); len(cs) != 0 {
				t.Fatalf("comments %+v, want none", cs)
			}
		})
	}
}

// TestBlockerWaitNoticeReadFails: a task key naming no task has no row
// that waits, so it gets no notice; a failed row read posts nothing and
// returns the error, so the action retries.
func TestBlockerWaitNoticeReadFails(t *testing.T) {
	f := newFake(t)
	ex := executor(f, nil)
	err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1"))
	if err != nil || len(f.posts(5)) != 0 {
		t.Fatalf("missing task: %v, %d comments; want none", err, len(f.posts(5)))
	}
	f.put(blockedTask(false))
	f.g.setStatus(5, store.StatusQueued)
	f.g.fail = errors.New("db down")
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); !errors.Is(err, f.g.fail) ||
		worker.IsPermanent(err) || len(f.posts(5)) != 0 {
		t.Fatalf("a failed row read: %v, %d comments; want the error and none", err, len(f.posts(5)))
	}
}
