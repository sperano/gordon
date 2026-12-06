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
// says the task waits.
func TestHoldActions(t *testing.T) {
	h := notice.Hold{Run: heldRun, Reason: notice.HoldLimit, Variant: "claude-opus", Running: 2, Limit: 2}
	want := []action.Action{
		{Key: "post-notice:vikunja/task/5:queued:" + heldRun + ":limit:claude-opus:2", Kind: action.PostNotice,
			Target: action.VikunjaTask(5), Value: notice.Queued, Detail: heldRun + ":limit:claude-opus:2:2"},
	}
	if got := route.HoldActions(5, 0, h, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("hold actions\n%+v\nwant\n%+v", got, want)
	}
	want[0].Key += ":2"
	if got := route.HoldActions(5, 0, h, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("the third hold notice's actions\n%+v\nwant\n%+v", got, want)
	}
}

// TestHoldActionsReactOnAFollowUpsRequest: a held follow-up's request
// gets the ⏳, keyed by the comment alone, so a later hold of the run
// (another reason, another seq) queues the same reaction.
func TestHoldActionsReactOnAFollowUpsRequest(t *testing.T) {
	limit := notice.Hold{Run: heldRun, Reason: notice.HoldLimit, Variant: "claude-opus", Running: 2, Limit: 2}
	branch := notice.Hold{Run: heldRun, Reason: notice.HoldBranch, Branch: "kelos/vikunja-5", Holder: "other-1"}
	want := action.Action{Key: "react:vikunja/comment/7:hourglass", Kind: action.React,
		Target: action.VikunjaComment(7), Value: "hourglass"}
	for i, s := range []struct {
		hold notice.Hold
		seq  int
	}{{limit, 0}, {branch, 1}} {
		got := route.HoldActions(5, 7, s.hold, s.seq)
		if plain := route.HoldActions(5, 0, s.hold, s.seq); len(got) != len(plain)+1 ||
			!reflect.DeepEqual(got[:len(plain)], plain) || got[len(plain)] != want {
			t.Fatalf("hold %d of a follow-up\n%+v\nwant\n%+v then %+v", i, got, plain, want)
		}
	}
}

// TestQueuedLabelIsNotRead: a task still carrying an old queued label,
// with or without a run held, gets no queued family: Gordon neither reads
// nor writes that label.
func TestQueuedLabelIsNotRead(t *testing.T) {
	tk := &event.Task{ID: 5, ProjectID: 136, Labels: []string{"queued"}, Buckets: []string{"Review"}}
	for _, runs := range [][]route.RunRecord{nil, {{Name: heldRun, Active: true, Family: run.VikunjaImplement, TaskID: 5}}} {
		dec := router().Decide(updated(t, task(5, 136, nil)), route.State{Task: tk}, replay.Ledger{Runs: runs})
		if fd, ok := familyOf(dec, run.VikunjaQueued); ok {
			t.Fatalf("runs %+v: queued family %+v, want none", runs, fd)
		}
	}
}

// TestDragCancelStopsAHeldRun: a held run dragged back is cancelled,
// then the stop notice is posted after the cancellation; no label comes
// off, whatever the task carries.
func TestDragCancelStopsAHeldRun(t *testing.T) {
	led := replay.Ledger{Runs: []route.RunRecord{{Name: heldRun, Active: true, Family: run.VikunjaImplement, TaskID: 5}},
		Doing: []route.DoingMark{{TaskID: 5, Entry: 1, InDoing: true}}}
	dragged := &event.Task{ID: 5, ProjectID: 136, Labels: []string{"queued", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"To-Do"}}
	fd, ok := familyOf(router().Decide(updated(t, task(5, 136, nil)), route.State{Task: dragged}, led), run.VikunjaDragCancel)
	cancel := "cancel-run:vikunja/task/5"
	want := []action.Action{
		{Key: cancel, Kind: action.CancelRun, Target: action.VikunjaTask(5), Detail: heldRun},
		{Key: "post-notice:vikunja/task/5:stop:" + heldRun, Kind: action.PostNotice, Target: action.VikunjaTask(5),
			Value: notice.Stop, Detail: heldRun, After: cancel},
	}
	if !ok || !reflect.DeepEqual(fd.Actions, want) {
		t.Fatalf("drag-cancel actions\n%+v\nwant\n%+v", fd.Actions, want)
	}
}
