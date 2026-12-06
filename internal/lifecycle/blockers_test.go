package lifecycle

import (
	"errors"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// queuedRow is task 5's row waiting for its blockers.
var queuedRow = map[int64]store.TaskStatus{5: store.StatusQueued}

func blockedTask(done bool, buckets ...string) Task {
	t := Task{ID: 5, ProjectID: 3, Done: done}
	for _, b := range buckets {
		t.Buckets = append(t.Buckets, Bucket{ID: 1, Title: b, ViewID: 1})
	}
	t.RelatedTasks = map[string][]Related{
		"blocked":  {{ID: 41, Title: "First", Index: 3}, {ID: 42, Title: "Done one", Index: 4, Done: true}, {ID: 43, Title: "Last", Index: 5}},
		"blocking": {{ID: 60, Title: "Not a blocker", Index: 9}},
	}
	return t
}

// TestBlockerWaitNotice: the notice lists the task's open blockers from
// its fresh read (a done blocker and the tasks it blocks left out) and is
// posted once per entry; the next entry's posts again. The card's bucket
// is not read: a start command leaves it in the backlog.
func TestBlockerWaitNotice(t *testing.T) {
	f := newFake(t)
	f.put(blockedTask(false, "To-Do"))
	ex, _ := projector(f, queuedRow)
	want := notice.Blocked{Web: "https://vikunja.example", DoingBucket: "Doing", Blockers: []event.Task{
		{ID: 41, Title: "First", Index: 3}, {ID: 43, Title: "Last", Index: 5}}}.Text()
	first := action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")
	for range 2 {
		if err := ex.Execute(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	if cs := f.comments[5]; len(cs) != 1 || cs[0].Comment != want+notice.ActionMarker(first.Key) {
		t.Fatalf("comments %+v, want one %q", cs, want)
	}
	second := action.Notice(action.VikunjaTask(5), notice.BlockerWait, "2")
	if err := ex.Execute(ctx, second); err != nil {
		t.Fatal(err)
	}
	if cs := f.comments[5]; len(cs) != 2 || cs[1].Comment != want+notice.ActionMarker(second.Key) {
		t.Fatalf("comments after a second entry %+v", cs)
	}
}

// TestBlockerWaitNoticeSkips: a task done, whose row no longer waits
// (started, cancelled back to the backlog, or none), or with every
// blocker done by the time the notice runs gets none, and the action
// completes.
func TestBlockerWaitNoticeSkips(t *testing.T) {
	unblocked := blockedTask(false, "Doing")
	unblocked.RelatedTasks["blocked"] = []Related{{ID: 41, Title: "First", Done: true}}
	cases := map[string]struct {
		task Task
		rows map[int64]store.TaskStatus
	}{
		"done":          {blockedTask(true, "Doing"), queuedRow},
		"running":       {blockedTask(false, "Doing"), map[int64]store.TaskStatus{5: store.StatusRunning}},
		"backlog":       {blockedTask(false, "Doing"), map[int64]store.TaskStatus{5: store.StatusBacklog}},
		"no row":        {blockedTask(false, "Doing"), nil},
		"blockers done": {unblocked, queuedRow},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put(c.task)
			ex, _ := projector(f, c.rows)
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); err != nil {
				t.Fatal(err)
			}
			if cs := f.comments[5]; len(cs) != 0 {
				t.Fatalf("comments %+v, want none", cs)
			}
		})
	}
}

// TestBlockerWaitNoticeReadFails: a failed task or row read posts
// nothing and returns the error, so the action retries.
func TestBlockerWaitNoticeReadFails(t *testing.T) {
	f := newFake(t)
	ex, rows := projector(f, queuedRow)
	err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1"))
	var status *ErrStatus
	if !errors.As(err, &status) || status.Status != http.StatusNotFound || status.Method != http.MethodGet ||
		len(f.comments[5]) != 0 {
		t.Fatalf("missing task: %v, %d comments", err, len(f.comments[5]))
	}
	f.put(blockedTask(false, "Doing"))
	rows.err = errors.New("db down")
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); !errors.Is(err, rows.err) ||
		len(f.comments[5]) != 0 {
		t.Fatalf("a failed row read: %v, %d comments; want the error and none", err, len(f.comments[5]))
	}
}
