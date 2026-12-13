package route_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const heldRun = "vik-5-sillage-impl-opus"

// TestHoldActions: a held run's writes are its hold notice alone, keyed
// by its place among the run's hold notices after the first: no label
// says the task waits, and a held follow-up's request gets no ⏳.
func TestHoldActions(t *testing.T) {
	h := notice.Hold{Run: heldRun, Reason: notice.HoldLimit, Variant: "claude-opus", Running: 2, Limit: 2}
	want := []action.Action{
		{Key: "post-notice:vikunja/task/5:queued:" + heldRun + ":limit:claude-opus:2", Kind: action.PostNotice,
			Target: action.VikunjaTask(5), Value: notice.Queued, Detail: heldRun + ":limit:claude-opus:2:2"},
	}
	if got := route.HoldActions(5, h, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("hold actions\n%+v\nwant\n%+v", got, want)
	}
	want[0].Key += ":2"
	if got := route.HoldActions(5, h, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("the third hold notice's actions\n%+v\nwant\n%+v", got, want)
	}
}

// TestQueuedLabelIsNotRead: a task still carrying an old queued label,
// with or without a run held, gets no queued family: Gordon neither reads
// nor writes that label.
func TestQueuedLabelIsNotRead(t *testing.T) {
	tk := &event.Task{ID: 5, ProjectID: 136, Labels: []string{"queued"}, Buckets: []string{"Review"}}
	for _, runs := range [][]route.RunRecord{nil, {{Name: heldRun, Active: true, Family: run.TaskImplement, TaskID: 5}}} {
		dec := router().DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: tk}, replay.Ledger{Runs: runs})
		if fd, ok := familyOf(dec, run.VikunjaQueued); ok {
			t.Fatalf("runs %+v: queued family %+v, want none", runs, fd)
		}
	}
}
