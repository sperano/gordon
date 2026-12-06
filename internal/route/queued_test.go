package route_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const heldRun = "vik-5-sillage-impl-opus"

func queuedRouter() route.Router {
	r := router()
	r.Config.Policy.QueuedLabel = "queued"
	return r
}

func queuedPolicy() profile.Policy {
	p := profile.Defaults().Policy
	p.QueuedLabel = "queued"
	return p
}

func TestHoldActions(t *testing.T) {
	h := notice.Hold{Run: heldRun, Reason: notice.HoldLimit, Variant: "claude-opus", Running: 2, Limit: 2}
	target := action.VikunjaTask(5)
	want := []action.Action{
		{Key: "add-label:vikunja/task/5:queued:" + heldRun, Kind: action.AddLabel, Target: target, Value: "queued",
			Detail: route.DetailHeld + heldRun},
		{Key: "post-notice:vikunja/task/5:queued:" + heldRun + ":limit:claude-opus:2", Kind: action.PostNotice,
			Target: target, Value: notice.Queued, Detail: heldRun + ":limit:claude-opus:2:2"},
		{Key: "remove-label:vikunja/task/5:queued:created:" + heldRun, Kind: action.RemoveLabel, Target: target,
			Value: "queued", Detail: route.DetailUnheld + heldRun, After: "submit-task:kelos/kelos-agents/" + heldRun},
	}
	if got := route.HoldActions(queuedPolicy(), 5, 0, h, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("hold actions\n%+v\nwant\n%+v", got, want)
	}
	want[1].Key += ":2"
	if got := route.HoldActions(queuedPolicy(), 5, 0, h, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("the third hold notice's actions\n%+v\nwant\n%+v", got, want)
	}
	if got := route.HoldActions(profile.Defaults().Policy, 5, 0, h, 0); got != nil {
		t.Fatalf("hold actions without a queued label: %+v", got)
	}
	if got := route.HoldActions(profile.Defaults().Policy, 5, 7, h, 0); got != nil {
		t.Fatalf("a follow-up's hold actions without a queued label: %+v", got)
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
		got := route.HoldActions(queuedPolicy(), 5, 7, s.hold, s.seq)
		if plain := route.HoldActions(queuedPolicy(), 5, 0, s.hold, s.seq); len(got) != len(plain)+1 ||
			!reflect.DeepEqual(got[:len(plain)], plain) || got[len(plain)] != want {
			t.Fatalf("hold %d of a follow-up\n%+v\nwant\n%+v then %+v", i, got, plain, want)
		}
	}
}

func TestHeldAndUnheldRun(t *testing.T) {
	for detail, want := range map[string][2]string{
		route.DetailHeld + heldRun:   {heldRun, ""},
		route.DetailUnheld + heldRun: {"", heldRun},
		heldRun:                      {"", ""},
		route.DetailClaim:            {"", ""},
		"":                           {"", ""},
	} {
		if got := [2]string{route.HeldRun(detail), route.UnheldRun(detail)}; got != want {
			t.Errorf("HeldRun, UnheldRun(%q) = %q, want %q", detail, got, want)
		}
	}
}

func TestReleaseAction(t *testing.T) {
	a, ok := route.ReleaseAction(queuedPolicy(), 5, heldRun)
	want := action.Action{Key: "remove-label:vikunja/task/5:queued:released:" + heldRun, Kind: action.RemoveLabel,
		Target: action.VikunjaTask(5), Value: "queued", Detail: route.DetailUnheld + heldRun}
	if !ok || a != want {
		t.Fatalf("release %+v (%v), want %+v", a, ok, want)
	}
	if _, ok := route.ReleaseAction(profile.Defaults().Policy, 5, heldRun); ok {
		t.Fatal("a release without a queued label")
	}
}

// queuedTask is task 5 of sillage, open, not in Doing (so no run starts).
func queuedTask(labels ...string) *event.Task {
	return &event.Task{ID: 5, ProjectID: 136, Labels: labels, Buckets: []string{"Review"}}
}

func TestQueuedCleanup(t *testing.T) {
	r := queuedRouter()
	d := updated(t, task(5, 136, nil))
	cases := []struct {
		name string
		runs []route.RunRecord
		want route.FamilyDecision
	}{
		{"no run held", []route.RunRecord{{Name: heldRun, Active: true, Exists: true, Family: run.VikunjaImplement, TaskID: 5}},
			route.FamilyDecision{Family: run.VikunjaQueued, Project: "sillage", Outcome: route.Act,
				Actions: []action.Action{{Key: "remove-label:vikunja/task/5:queued:cleared", Kind: action.RemoveLabel,
					Target: action.VikunjaTask(5), Value: "queued"}}}},
		{"a follow-up held", []route.RunRecord{{Name: "vikunja-fu-sillage-5-c9", Active: true, Family: run.VikunjaFollowUp, TaskID: 5}},
			route.FamilyDecision{Family: run.VikunjaQueued, Project: "sillage", Outcome: route.Ignore, Reason: route.ReasonRunHeld}},
		{"a run ended with no Task", []route.RunRecord{{Name: heldRun, Family: run.VikunjaImplement, TaskID: 5}},
			route.FamilyDecision{Family: run.VikunjaQueued, Project: "sillage", Outcome: route.Act,
				Actions: []action.Action{{Key: "remove-label:vikunja/task/5:queued:cleared", Kind: action.RemoveLabel,
					Target: action.VikunjaTask(5), Value: "queued"}}}},
		{"a review held", []route.RunRecord{{Name: "review", Active: true, Family: run.PRReview, TaskID: 5}},
			route.FamilyDecision{Family: run.VikunjaQueued, Project: "sillage", Outcome: route.Act,
				Actions: []action.Action{{Key: "remove-label:vikunja/task/5:queued:cleared", Kind: action.RemoveLabel,
					Target: action.VikunjaTask(5), Value: "queued"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd, ok := familyOf(r.Decide(d, route.State{Task: queuedTask("queued")}, replay.Ledger{Runs: c.runs}), run.VikunjaQueued)
			if !ok || !reflect.DeepEqual(fd, c.want) {
				t.Fatalf("cleanup %+v (found %v), want %+v", fd, ok, c.want)
			}
		})
	}
	if fd, ok := familyOf(r.Decide(d, route.State{Task: queuedTask()}, replay.Ledger{}), run.VikunjaQueued); ok {
		t.Fatalf("a task without the label got a cleanup: %+v", fd)
	}
	if fd, ok := familyOf(router().Decide(d, route.State{Task: queuedTask("queued")}, replay.Ledger{}), run.VikunjaQueued); ok {
		t.Fatalf("a cleanup with no queued label configured: %+v", fd)
	}
}

// TestDragCancelTakesQueuedOff: a held run dragged back is cancelled,
// then the queued label goes, as does the in-progress label (written
// whatever the task carries); the stop notice follows the label.
func TestDragCancelTakesQueuedOff(t *testing.T) {
	r := queuedRouter()
	led := replay.Ledger{Runs: []route.RunRecord{{Name: heldRun, Active: true, Family: run.VikunjaImplement, TaskID: 5}},
		Doing: []route.DoingMark{{TaskID: 5, Entry: 1, InDoing: true}}}
	dragged := &event.Task{ID: 5, ProjectID: 136, Labels: []string{"queued"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"To-Do"}}
	fd, ok := familyOf(r.Decide(updated(t, task(5, 136, nil)), route.State{Task: dragged}, led), run.VikunjaDragCancel)
	cancel, unlabel := "cancel-run:vikunja/task/5", "remove-label:vikunja/task/5:in progress"
	want := []action.Action{
		{Key: cancel, Kind: action.CancelRun, Target: action.VikunjaTask(5), Detail: heldRun},
		{Key: "remove-label:vikunja/task/5:queued:stopped", Kind: action.RemoveLabel, Target: action.VikunjaTask(5),
			Value: "queued", After: cancel},
		{Key: unlabel, Kind: action.RemoveLabel, Target: action.VikunjaTask(5), Value: "in progress", After: cancel},
		{Key: "post-notice:vikunja/task/5:stop:" + heldRun, Kind: action.PostNotice, Target: action.VikunjaTask(5),
			Value: notice.Stop, Detail: heldRun, After: unlabel},
	}
	if !ok || !reflect.DeepEqual(fd.Actions, want) {
		t.Fatalf("drag-cancel actions\n%+v\nwant\n%+v", fd.Actions, want)
	}
	dragged.Labels = nil
	fd, _ = familyOf(r.Decide(updated(t, task(5, 136, nil)), route.State{Task: dragged}, led), run.VikunjaDragCancel)
	if got := kinds(fd.Actions); !slices.Equal(got, []action.Kind{action.CancelRun, action.RemoveLabel, action.PostNotice}) {
		t.Fatalf("drag-cancel of a task without queued: %v, want the cancel, the in-progress removal and the notice", got)
	}
}
