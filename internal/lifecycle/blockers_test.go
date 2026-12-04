package lifecycle

import (
	"errors"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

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
// posted once per entry; the next entry's posts again.
func TestBlockerWaitNotice(t *testing.T) {
	f := newFake(t)
	f.put(blockedTask(false, "Doing"))
	ex := executor(f, nil)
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

// TestBlockerWaitNoticeSkips: a task done, out of Doing, or with every
// blocker done by the time the notice runs gets none, and the action
// completes.
func TestBlockerWaitNoticeSkips(t *testing.T) {
	unblocked := blockedTask(false, "Doing")
	unblocked.RelatedTasks["blocked"] = []Related{{ID: 41, Title: "First", Done: true}}
	cases := map[string]Task{
		"done":          blockedTask(true, "Doing"),
		"not in Doing":  blockedTask(false, "To-Do"),
		"blockers done": unblocked,
	}
	for name, task := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.put(task)
			if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); err != nil {
				t.Fatal(err)
			}
			if cs := f.comments[5]; len(cs) != 0 {
				t.Fatalf("comments %+v, want none", cs)
			}
		})
	}
}

// TestBlockerWaitNoticeReadFails: a failed task read posts nothing and
// returns the error, so the action retries.
func TestBlockerWaitNoticeReadFails(t *testing.T) {
	f := newFake(t)
	err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1"))
	var status *ErrStatus
	if !errors.As(err, &status) || status.Status != http.StatusNotFound || status.Method != http.MethodGet ||
		len(f.comments[5]) != 0 {
		t.Fatalf("missing task: %v, %d comments", err, len(f.comments[5]))
	}
}
