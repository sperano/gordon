package lifecycle

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/worker"
)

// TestOverlapNoticesArePostedOnce pins the sibling pull request notices:
// the parent's pair notice names both subtasks, earlier first, the
// task's merge-held notice its head and the earlier subtask; each posts
// once however often it is queued (a redelivered or repeated decision),
// and a detail naming no task is refused for good.
func TestOverlapNoticesArePostedOnce(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First"})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second"})
	ex := executor(f, nil)
	pair := action.Notice(action.VikunjaTask(40), notice.PROverlap, notice.Pair{Earlier: 41, Later: 42}.Detail())
	held := action.Notice(action.VikunjaTask(42), notice.MergeHeld, notice.Held{SHA: "0123456789abcdef", Earlier: 41}.Detail())
	for range 2 {
		for _, a := range []action.Action{pair, held} {
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
		}
	}
	if cs := f.comments[40]; len(cs) != 1 || !strings.Contains(cs[0].Comment, "SIBLING PULL REQUESTS OVERLAP") ||
		strings.Index(cs[0].Comment, "#1 First") > strings.Index(cs[0].Comment, "#2 Second") {
		t.Fatalf("parent comments %+v, want one pair notice, First first", cs)
	}
	if cs := f.comments[42]; len(cs) != 1 || !strings.Contains(cs[0].Comment, "MERGE WHEN GREEN WAITS") ||
		!strings.Contains(cs[0].Comment, "<code>01234567</code>") || !strings.Contains(cs[0].Comment, "#1 First") {
		t.Fatalf("task comments %+v, want one held notice", cs)
	}
	for _, bad := range []action.Action{action.Notice(action.VikunjaTask(40), notice.PROverlap, "x"),
		action.Notice(action.VikunjaTask(42), notice.MergeHeld, "abc")} {
		if err := ex.Execute(ctx, bad); !worker.IsPermanent(err) {
			t.Errorf("%s: %v, want a permanent error", bad.Key, err)
		}
	}
}
