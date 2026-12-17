package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// splitParent is agentParent with its created agent subtasks as its
// fresh subtask relations, each done when its row is closed, and the
// owner's extra subtasks.
func splitParent(items []route.AgentSubtask, owners ...event.Related) route.State {
	st := agentParent(items...)
	for _, a := range items {
		if a.Subtask != 0 {
			done := a.Status == route.StatusDone || a.Status == route.StatusWontDo
			st.Task.Relations.Subtasks = append(st.Task.Relations.Subtasks, event.Related{ID: a.Subtask, Done: done})
		}
	}
	st.Task.Relations.Subtasks = append(st.Task.Relations.Subtasks, owners...)
	return st
}

// settledItems are two agent subtasks of parent 40, one done, one closed
// as won't do, and a third the owner rejected (closed as won't do).
func settledItems() []route.AgentSubtask {
	a := route.ProposalApproved
	return []route.AgentSubtask{agentSub(1, a, route.StatusDone, true), agentSub(2, a, route.StatusWontDo, true),
		agentSub(3, route.ProposalRejected, route.StatusWontDo, false)}
}

func decideSplit(t *testing.T, st route.State, led replay.Ledger) route.Decision {
	t.Helper()
	return router().DecideAuthenticated(updated(t, task(40, sillage, nil)), st, led)
}

// TestSplitParentClosesOnceItsSubtasksSettle pins the case a chain label
// never covered: a task its agent split (create_subtasks), its subtasks
// started one after the other as a chain's, closes as a complete chain
// does once every subtask is finished (done, won't do, rejected, or an
// owner's subtask archived with its row closed), from any open row.
func TestSplitParentClosesOnceItsSubtasksSettle(t *testing.T) {
	archived := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou},
		{TaskID: 60, Status: route.StatusDone}}, Archived: []int64{60}}
	// The discuss label is inert: it no longer holds the parent open.
	discussLabelled := splitParent(settledItems())
	discussLabelled.Task.Labels = []string{"discuss"}
	cases := []struct {
		name string
		st   route.State
		led  replay.Ledger
	}{
		{"waiting on the owner", splitParent(settledItems()),
			replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}}},
		{"running row, no live run", splitParent(settledItems()),
			replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}}}},
		{"owner's archived closed subtask", splitParent(settledItems(), event.Related{ID: 60}), archived},
		{"the inert discuss label", discussLabelled,
			replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := decideSplit(t, c.st, c.led)
			fd, ok := familyOf(d, run.TaskSubtasks)
			if !ok {
				t.Fatalf("no subtasks family in %+v", d)
			}
			expectFamily(t, fd, run.TaskSubtasks, route.Act, route.ReasonChainComplete)
			if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
				t.Errorf("wrote %v, want %v", keys, closeWrites)
			}
			expectChange(t, d.StatusChange, nil)
		})
	}
}

// firedWake is a split parent whose wake 7 fired: it reported its
// subtasks.
func firedWake() route.State {
	st := splitParent(settledItems())
	for i := range st.AgentSubtasks.Items {
		st.AgentSubtasks.Items[i].Reported = true
	}
	st.AgentSubtasks.Fired = []int64{firedWakeID}
	return st
}

const firedWakeID = 7

// earlierWakeID is the wake fired before firedWakeID in twoWakesFired.
const earlierWakeID = 6

// twoWakesFired is firedWake whose wakes 6 then 7 fired.
func twoWakesFired() route.State {
	st := firedWake()
	st.AgentSubtasks.Fired = []int64{earlierWakeID, firedWakeID}
	return st
}

// wakesDecided is a ledger where the commands of the given wakes on
// task 40 were decided, with no run.
func wakesDecided(ids ...int64) replay.Ledger {
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}}
	for _, id := range ids {
		led.Deliveries = append(led.Deliveries, event.WakeCommand(40, id).DeliveryKey())
	}
	return led
}

// wakeDecided is a ledger where wake 7's command on task 40 was decided.
func wakeDecided(runs ...route.RunRecord) replay.Ledger {
	return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}},
		Deliveries: []string{"command/task/40/gordon-wake-7"}, Runs: runs}
}

// TestSplitParentClosesOnceItsWakeRunEnded pins the regression where a
// fired wake held its parent forever: once the wake's command was
// decided and its run ended (or none was started), the parent closes.
func TestSplitParentClosesOnceItsWakeRunEnded(t *testing.T) {
	ended := route.RunRecord{Name: "grdn-40-x-wake-w7", Exists: true, Family: run.TaskWake, TaskID: 40}
	for name, led := range map[string]replay.Ledger{"run ended": wakeDecided(ended), "no run": wakeDecided()} {
		t.Run(name, func(t *testing.T) {
			d := decideSplit(t, firedWake(), led)
			fd, _ := familyOf(d, run.TaskSubtasks)
			expectFamily(t, fd, run.TaskSubtasks, route.Act, route.ReasonChainComplete)
			if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
				t.Errorf("wrote %v, want %v", keys, closeWrites)
			}
		})
	}
}

// TestSplitParentClosesOnceEveryFiredWakeIsDecided pins that a parent
// whose wakes 6 and 7 fired closes once both commands are decided.
func TestSplitParentClosesOnceEveryFiredWakeIsDecided(t *testing.T) {
	d := decideSplit(t, twoWakesFired(), wakesDecided(earlierWakeID, firedWakeID))
	fd, _ := familyOf(d, run.TaskSubtasks)
	expectFamily(t, fd, run.TaskSubtasks, route.Act, route.ReasonChainComplete)
	if keys := replay.WriteKeys(d); !slices.Equal(keys, closeWrites) {
		t.Errorf("wrote %v, want %v", keys, closeWrites)
	}
}

// TestSplitParentHeldOpen pins the split parents left open once their
// subtasks are finished: a pending wake, one fired (of one or several)
// whose command is not decided yet or whose run is live (its agent continues the work), a
// start waiting (queued), a live run of its own, its pull request open,
// the no-agent label.
func TestSplitParentHeldOpen(t *testing.T) {
	waiting := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}}
	pending := splitParent(settledItems())
	pending.AgentSubtasks.Wake = &route.PendingWake{ID: 1, Members: []int64{1, 2}}
	wakeLive := wakeDecided(route.RunRecord{Name: "grdn-40-x-wake-w7", Active: true, Exists: true,
		Family: run.TaskWake, TaskID: 40})
	liveRun := replay.Ledger{Tasks: waiting.Tasks,
		Runs: []route.RunRecord{{Name: "grdn-40-x", Active: true, Exists: true, Family: run.TaskWake, TaskID: 40}}}
	labelled := func(l string) route.State {
		st := splitParent(settledItems())
		st.Task.Labels = []string{l}
		return st
	}
	cases := []struct {
		name string
		st   route.State
		led  replay.Ledger
	}{
		{"wake pending", pending, waiting},
		{"wake fired, command not decided", firedWake(), waiting},
		{"wake fired, its run live", firedWake(), wakeLive},
		{"two wakes fired, only the first decided", twoWakesFired(), wakesDecided(earlierWakeID)},
		{"two wakes fired, only the last decided", twoWakesFired(), wakesDecided(firedWakeID)},
		{"start queued", splitParent(settledItems()),
			replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusQueued}}}},
		{"run live", splitParent(settledItems()), liveRun},
		{"pull request open", labelled("pr open"), waiting},
		{"no-agent", labelled("no-agent"), waiting},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := decideSplit(t, c.st, c.led)
			fd, _ := familyOf(d, run.TaskSubtasks)
			expectFamily(t, fd, run.TaskSubtasks, route.Ignore, route.ReasonCompleteHeld)
			if keys := replay.WriteKeys(d); len(keys) != 0 {
				t.Errorf("wrote %v, want nothing", keys)
			}
		})
	}
}

// TestSplitParentNotComplete pins the split parents that are not
// complete, so no subtasks family closes them: a subtask open (the
// agent's or the owner's), a proposal waiting for the owner's go, one
// approved and not created yet, one that failed to be created, and a
// task with subtasks but none its agent's.
func TestSplitParentNotComplete(t *testing.T) {
	waiting := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}}
	with := func(extra route.AgentSubtask) route.State {
		return splitParent(append(settledItems(), extra))
	}
	cases := []struct {
		name string
		st   route.State
	}{
		{"agent subtask in review", with(agentSub(4, route.ProposalApproved, route.StatusReview, true))},
		{"owner's subtask open", splitParent(settledItems(), event.Related{ID: 60})},
		{"proposal waiting", with(route.AgentSubtask{ID: 4, State: route.ProposalProposed})},
		{"approved, not created", with(route.AgentSubtask{ID: 4, State: route.ProposalApproved})},
		{"failed", with(route.AgentSubtask{ID: 4, State: route.ProposalFailed})},
		{"owner's subtasks only", splitParent(nil, event.Related{ID: 60, Done: true})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := decideSplit(t, c.st, waiting)
			if keys := replay.WriteKeys(d); slices.Contains(keys, "mark-done:task/40") {
				t.Errorf("wrote %v, want no close", keys)
			}
			if fd, ok := familyOf(d, run.TaskSubtasks); ok && fd.Reason == route.ReasonChainComplete {
				t.Errorf("subtasks family %+v, want no completion", fd)
			}
		})
	}
}

// TestClosedOrArchivedSplitParentIsLeftAlone pins that a split parent
// already closed, or archived (read-only), gets no family: no notice, no
// close.
func TestClosedOrArchivedSplitParentIsLeftAlone(t *testing.T) {
	done := splitParent(settledItems())
	done.Task.Done = true
	archived := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusWaitingOnYou}}, Archived: []int64{40}}
	for name, c := range map[string]struct {
		st  route.State
		led replay.Ledger
	}{"done": {done, replay.Ledger{}}, "archived": {splitParent(settledItems()), archived}} {
		t.Run(name, func(t *testing.T) {
			d := decideSplit(t, c.st, c.led)
			if fd, ok := familyOf(d, run.TaskSubtasks); ok {
				t.Errorf("subtasks family %+v, want none", fd)
			}
			if keys := replay.WriteKeys(d); len(keys) != 0 {
				t.Errorf("wrote %v, want nothing", keys)
			}
		})
	}
}

// TestHeldRunningSplitParentWaitsOnTheOwner pins that a finished split
// parent left open by a label or its open pull request, still running
// from its subtasks' start with no run of its own, waits on the owner
// (subtasks-settled) instead of staying running; one with a live run
// of its own stays held, its status unchanged.
func TestHeldRunningSplitParentWaitsOnTheOwner(t *testing.T) {
	labelled := func(l string) route.State {
		st := splitParent(settledItems())
		st.Task.Labels = []string{l}
		return st
	}
	for _, l := range []string{"pr open", "no-agent"} {
		t.Run(l, func(t *testing.T) {
			change, fd, ok := decideParentStatus(t, labelled(l), parentLedger(route.StatusRunning))
			if !ok {
				t.Fatal("no subtasks family")
			}
			expectFamily(t, fd, run.TaskSubtasks, route.Ignore, route.ReasonSubtasksSettled)
			want := []string{route.StatusRunning}
			if change == nil || change.TaskID != 40 || change.Status != route.StatusWaitingOnYou ||
				!slices.Equal(change.From, want) {
				t.Errorf("status change %+v, want 40 waiting on you from running", change)
			}
		})
	}
	t.Run("run live", func(t *testing.T) {
		live := route.RunRecord{Name: "grdn-40-x", Active: true, Exists: true, Family: run.TaskWake, TaskID: 40}
		d := decideSplit(t, labelled("pr open"), parentLedger(route.StatusRunning, live))
		fd, _ := familyOf(d, run.TaskSubtasks)
		expectFamily(t, fd, run.TaskSubtasks, route.Ignore, route.ReasonCompleteHeld)
		if d.StatusChange != nil {
			t.Errorf("status change %+v, want none", d.StatusChange)
		}
	})
}
