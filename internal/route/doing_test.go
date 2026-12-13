package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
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

// TestDoingMarkOnRequeue pins a synthetic delivery: a card found in Doing
// that no decision saw there yet is an entry too.
func TestDoingMarkOnRequeue(t *testing.T) {
	d := router().DecideAuthenticated(synthetic(t, 5, 136, map[string]any{"requeue": "x", "depth": route.MaxRequeueDepth}),
		route.State{Task: fresh(5, 136, nil)}, doingLedger(0, false))
	expectMark(t, d, route.DoingMark{TaskID: 5, Entry: 1, InDoing: true})
}

// TestDoingMarkPerEntry pins that a card still in Doing keeps its entry,
// that leaving Doing is recorded, and that coming back is a new entry.
func TestDoingMarkPerEntry(t *testing.T) {
	r := router()
	first := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, replay.Ledger{})
	expectMark(t, first, route.DoingMark{TaskID: 5, Entry: 1, InDoing: true})

	again := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, doingLedger(1, true))
	expectMark(t, again, route.DoingMark{TaskID: 5, Entry: 1, InDoing: true})

	out := &event.Task{ID: 5, ProjectID: 136, Buckets: []string{"To-Do"}}
	left := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: out}, doingLedger(1, true))
	expectMark(t, left, route.DoingMark{TaskID: 5, Entry: 1, InDoing: false})

	back := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil)}, doingLedger(1, false))
	expectMark(t, back, route.DoingMark{TaskID: 5, Entry: 2, InDoing: true})
}

// TestDoingMarkOfEveryTask pins that the mark is recorded whatever the
// start decides: an agent assigned, none, no-agent, running, a chain
// parent, several agents; a done task or one out of Doing is not in Doing.
func TestDoingMarkOfEveryTask(t *testing.T) {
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
		{"unassigned", fresh(5, 136, nil), replay.Ledger{}, true},
		{"no-agent", fresh(5, 136, []string{"no-agent"}), replay.Ledger{}, true},
		{"running", fresh(5, 136, nil), running, true},
		{"chain parent", fresh(5, 136, []string{"chain"}), replay.Ledger{}, true},
		{"two agents", fresh(5, 136, nil, "claude-opus", "claude-sonnet"), replay.Ledger{}, true},
		{"done", done, replay.Ledger{}, false},
		{"not in Doing", &event.Task{ID: 5, ProjectID: 136, Buckets: []string{"To-Do"}}, replay.Ledger{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(updated(t, task(5, 136, c.task.Labels, c.task.Assignees...)), route.State{Task: c.task}, c.led)
			entry := 0
			if c.in {
				entry = 1
			}
			expectMark(t, d, route.DoingMark{TaskID: 5, Entry: entry, InDoing: c.in})
		})
	}
	assigned := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: fresh(5, 136, nil, "claude-opus")}, replay.Ledger{})
	if fd := assigned.Families[0]; fd.Outcome != route.Dispatch {
		t.Errorf("assigned task %s/%q, want dispatch", fd.Outcome, fd.Reason)
	}
}
