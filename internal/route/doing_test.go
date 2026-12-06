package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	unassignedNotice1 = "post-notice:vikunja/task/5:doing-unassigned:1"
	actionNeededAdd   = "add-label:vikunja/task/5:action-needed"
)

func doingLedger(entry int, in bool) replay.Ledger {
	return replay.Ledger{Doing: []route.DoingMark{{TaskID: 5, Entry: entry, InDoing: in}}}
}

func expectMark(t *testing.T, d route.Decision, want route.DoingMark) {
	t.Helper()
	if d.Doing == nil || *d.Doing != want {
		t.Fatalf("doing mark %+v, want %+v", d.Doing, want)
	}
}

func expectNoUnassigned(t *testing.T, d route.Decision) {
	t.Helper()
	if fd, ok := familyOf(d, run.VikunjaDoingUnassigned); ok {
		t.Fatalf("doing-unassigned decided: %+v", fd)
	}
}

// TestDoingUnassignedOnEntry pins the notice on a card the owner moved to
// Doing with nobody assigned: the notice keyed by the entry, then
// action-needed (while the task is undone), and the entry recorded.
func TestDoingUnassignedOnEntry(t *testing.T) {
	d := router().Decide(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, replay.Ledger{})
	fd, ok := familyOf(d, run.VikunjaDoingUnassigned)
	if !ok {
		t.Fatalf("no doing-unassigned family in %+v", d)
	}
	expectFamily(t, fd, run.VikunjaDoingUnassigned, route.Act, route.ReasonNoAgentAssignee)
	expectActions(t, fd, []string{unassignedNotice1, actionNeededAdd}, map[string]string{
		unassignedNotice1: "", actionNeededAdd: unassignedNotice1})
	if a := fd.Actions[0]; a.Kind != action.PostNotice || a.Value != "doing-unassigned" || a.Detail != "1" {
		t.Errorf("notice %+v", a)
	}
	if a := fd.Actions[1]; a.Kind != action.AddLabel || a.Value != "action-needed" || a.Detail != route.DetailUnlessDone {
		t.Errorf("label %+v", a)
	}
	expectMark(t, d, route.DoingMark{TaskID: 5, Entry: 1, InDoing: true})
	if d.Outcome != route.Act {
		t.Errorf("outcome %s, want act", d.Outcome)
	}
}

// TestDoingUnassignedOnReconcile pins the reconciliation path: a card
// found in Doing that no decision saw there yet is an entry too.
func TestDoingUnassignedOnReconcile(t *testing.T) {
	d := router().Decide(synthetic(t, 5, 136, map[string]any{"reconcile": "x", "depth": route.MaxRequeueDepth}),
		route.State{Task: fresh(5, 136, nil)}, doingLedger(0, false))
	fd, ok := familyOf(d, run.VikunjaDoingUnassigned)
	if !ok {
		t.Fatalf("no doing-unassigned family in %+v", d)
	}
	expectActions(t, fd, []string{unassignedNotice1, actionNeededAdd}, nil)
}

// TestDoingUnassignedOncePerEntry pins that a card still in Doing gets no
// second notice, that leaving Doing is recorded, and that coming back is
// a new entry with its own notice key.
func TestDoingUnassignedOncePerEntry(t *testing.T) {
	r := router()
	again := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, doingLedger(1, true))
	expectNoUnassigned(t, again)
	expectMark(t, again, route.DoingMark{TaskID: 5, Entry: 1, InDoing: true})

	out := &event.Task{ID: 5, ProjectID: 136, Buckets: []string{"To-Do"}}
	left := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: out}, doingLedger(1, true))
	expectNoUnassigned(t, left)
	expectMark(t, left, route.DoingMark{TaskID: 5, Entry: 1, InDoing: false})

	back := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, doingLedger(1, false))
	fd, ok := familyOf(back, run.VikunjaDoingUnassigned)
	if !ok {
		t.Fatalf("no notice on re-entry: %+v", back)
	}
	expectActions(t, fd, []string{"post-notice:vikunja/task/5:doing-unassigned:2", actionNeededAdd}, nil)
	expectMark(t, back, route.DoingMark{TaskID: 5, Entry: 2, InDoing: true})
}

// TestDoingUnassignedSkips pins the entries that get no notice: an agent
// assigned (the run starts), no-agent, and the tasks the start skips for
// a reason of its own (done, running, a chain parent with its own
// no-agent notice, several agents: a conflict).
func TestDoingUnassignedSkips(t *testing.T) {
	r := router()
	done := fresh(5, 136, nil)
	done.Done = true
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusRunning}}}
	cases := []struct {
		name string
		task *event.Task
		led  replay.Ledger
		in   bool
	}{
		{"agent assigned", fresh(5, 136, nil, "claude-opus"), replay.Ledger{}, true},
		{"no-agent", fresh(5, 136, []string{"no-agent"}), replay.Ledger{}, true},
		{"running", fresh(5, 136, nil), running, true},
		{"chain parent", fresh(5, 136, []string{"chain"}), replay.Ledger{}, true},
		{"two agents", fresh(5, 136, nil, "claude-opus", "claude-sonnet"), replay.Ledger{}, true},
		{"done", done, replay.Ledger{}, false},
		{"not in Doing", &event.Task{ID: 5, ProjectID: 136, Buckets: []string{"To-Do"}}, replay.Ledger{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(updated(t, task(5, 136, c.task.Labels, c.task.Assignees...)), route.State{Task: c.task}, c.led)
			expectNoUnassigned(t, d)
			entry := 0
			if c.in {
				entry = 1
			}
			expectMark(t, d, route.DoingMark{TaskID: 5, Entry: entry, InDoing: c.in})
		})
	}
	assigned := r.Decide(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: fresh(5, 136, nil, "claude-opus")}, replay.Ledger{})
	if fd := assigned.Families[0]; fd.Outcome != route.Dispatch {
		t.Errorf("assigned task %s/%q, want dispatch", fd.Outcome, fd.Reason)
	}
}

// TestDoingUnassignedKeepsActionNeeded pins that a task already carrying
// action-needed gets the notice only.
func TestDoingUnassignedKeepsActionNeeded(t *testing.T) {
	d := router().Decide(updated(t, task(5, 136, []string{"action-needed"})),
		route.State{Task: fresh(5, 136, []string{"action-needed"})}, replay.Ledger{})
	fd, ok := familyOf(d, run.VikunjaDoingUnassigned)
	if !ok {
		t.Fatalf("no doing-unassigned family in %+v", d)
	}
	expectActions(t, fd, []string{unassignedNotice1}, nil)
}
