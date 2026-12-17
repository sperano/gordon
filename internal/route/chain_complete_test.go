package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// closeWrites are what a complete parent 40 writes: the closed chain-done
// notice and the mark-done after it.
var closeWrites = []string{"mark-done:vikunja/task/40", "post-notice:vikunja/task/40:chain-done:closed"}

// TestChainCompleteClosesEveryChain pins that a complete chain closes at
// every level: nested (a parent carries the chain label), top-level (a
// plain parent, none, or unread parents), whatever its row says (under
// way, idle, or in review from before top-level chains closed). Its row
// changes with the close, not in the decision; no card is moved.
func TestChainCompleteClosesEveryChain(t *testing.T) {
	r := router()
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}},
		Doing: []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}}
	row := func(status string) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: status}}}
	}
	cases := []struct {
		name string
		st   route.State
		led  replay.Ledger
	}{
		{"nested", completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true), running},
		{"plain parent", completeChain([]event.Task{{ID: 30, Labels: []string{"bug"}}}, true), running},
		{"no parent", completeChain(nil, true), running},
		{"parents unread", completeChain(nil, false), running},
		{"waiting on the owner", completeChain(nil, false), row(route.StatusWaitingOnYou)},
		{"in review", completeChain(nil, false), row(route.StatusReview)},
		{"idle row", completeChain(nil, false), row(route.StatusBacklog)},
		{"no row", completeChain(nil, false), replay.Ledger{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), c.st, c.led)
			fd, ok := familyOf(d, run.VikunjaChain)
			if !ok {
				t.Fatalf("no chain family in %+v", d)
			}
			expectFamily(t, fd, run.VikunjaChain, route.Act, route.ReasonChainComplete)
			if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
				t.Errorf("wrote %v, want %v", keys, closeWrites)
			}
			expectChange(t, d.StatusChange, nil)
		})
	}
}

// TestCompleteChainHeldOpen pins the parents a complete chain leaves
// open: a live run of its own (an implementation's or a follow-up's), its
// pull request open, the no-agent or the plan (discuss) label. Each is
// ignored, writing nothing and changing no status.
func TestCompleteChainHeldOpen(t *testing.T) {
	live := func(f run.Family) replay.Ledger {
		led := runningLedger()
		led.Runs = []route.RunRecord{{Name: "grdn-40-x", Active: true, Exists: true, Family: f, TaskID: 40}}
		return led
	}
	labelled := func(l string) route.State {
		st := completeChain(nil, false)
		st.Task.Labels = append(st.Task.Labels, l)
		return st
	}
	cases := []struct {
		name string
		st   route.State
		led  replay.Ledger
	}{
		{"implementation run live", completeChain(nil, false), live(run.TaskImplement)},
		{"follow-up run live", completeChain(nil, false), live(run.TaskFollowUp)},
		{"pull request open", labelled("pr open"), runningLedger()},
		{"no-agent", labelled("no-agent"), runningLedger()},
		{"plan", labelled("discuss"), runningLedger()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), c.st, c.led)
			fd, _ := familyOf(d, run.VikunjaChain)
			expectFamily(t, fd, run.VikunjaChain, route.Ignore, route.ReasonCompleteHeld)
			if keys := replay.WriteKeys(d); len(keys) != 0 {
				t.Errorf("wrote %v, want nothing", keys)
			}
			expectChange(t, d.StatusChange, nil)
		})
	}
}

// TestFinishedRunDoesNotHoldTheChain pins that only a live run holds a
// complete chain open: a finished one of its own does not.
func TestFinishedRunDoesNotHoldTheChain(t *testing.T) {
	led := runningLedger()
	led.Runs = []route.RunRecord{{Name: "grdn-40-x", Exists: true, Family: run.TaskFollowUp, TaskID: 40}}
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), completeChain(nil, false), led)
	if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
		t.Errorf("wrote %v, want %v", keys, closeWrites)
	}
}

// TestHeldSubtaskKeepsTheChainOpen pins that a subtask the owner stopped
// (the chain started it, its row is idle) keeps the chain from closing:
// it is held, not finished.
func TestHeldSubtaskKeepsTheChainOpen(t *testing.T) {
	st := completeChain(nil, false)
	st.Task.Relations.Subtasks = append(st.Task.Relations.Subtasks, event.Related{ID: 42})
	st.Subtasks = append(st.Subtasks, event.Task{ID: 42, ProjectID: 136, Index: 2})
	st.Comments = []event.TaskComment{chainStartedComment(42)}
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, runningLedger())
	if keys := replay.WriteKeys(d); !slices.Equal(keys, []string{"post-notice:vikunja/task/40:chain-stopped:42"}) {
		t.Errorf("wrote %v, want only the chain-stopped notice", keys)
	}
}

// TestRelatedTaskStaysOutOfTheCount pins that an open task merely related
// to the parent (not its subtask) does not keep a complete chain open.
func TestRelatedTaskStaysOutOfTheCount(t *testing.T) {
	st := completeChain(nil, false)
	st.Task.Relations.Related = []event.Related{{ID: 50, ProjectID: 136}}
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, runningLedger())
	if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
		t.Errorf("wrote %v, want %v", keys, closeWrites)
	}
}

// TestCompleteChainDecidedAgainWritesTheSameKeys pins idempotency: a
// second decision of the same complete chain asks for the same writes,
// by the same keys, which the outbox records once; once the parent is
// done, a decision writes nothing.
func TestCompleteChainDecidedAgainWritesTheSameKeys(t *testing.T) {
	r := router()
	first := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), completeChain(nil, false), runningLedger())
	again := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), completeChain(nil, false), runningLedger())
	if a, b := replay.WriteKeys(first), replay.WriteKeys(again); !slices.Equal(a, closeWrites) || !slices.Equal(b, a) {
		t.Errorf("first wrote %v, second %v, want %v twice", a, b, closeWrites)
	}
	done := completeChain(nil, false)
	done.Task.Done = true
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), done, runningLedger())
	if keys := replay.WriteKeys(d); len(keys) != 0 {
		t.Errorf("the closed parent wrote %v, want nothing", keys)
	}
}

// TestArchivedCompleteChainIsLeftAlone pins that an archived parent
// (read-only) is never closed nor sent a notice, complete or not.
func TestArchivedCompleteChainIsLeftAlone(t *testing.T) {
	led := runningLedger()
	led.Archived = []int64{40}
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), completeChain(nil, false), led)
	fd, _ := familyOf(d, run.VikunjaChain)
	expectFamily(t, fd, run.VikunjaChain, route.Ignore, route.ReasonTaskArchived)
	if keys := replay.WriteKeys(d); len(keys) != 0 {
		t.Errorf("wrote %v, want nothing", keys)
	}
}
