package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const blockerWait1 = "post-notice:vikunja/task/5:blocker-wait:1"

// blockedBy is fresh() with an open blocker in another project and,
// when done, a done one.
func blockedBy(labels []string, assignees ...string) *event.Task {
	t := fresh(5, 136, labels, assignees...)
	t.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: 3}, {ID: 10, ProjectID: 136, Done: true}}
	return t
}

func expectNoBlockerWait(t *testing.T, d route.Decision) {
	t.Helper()
	if fd, ok := familyOf(d, run.VikunjaBlockerWait); ok {
		t.Fatalf("blocker-wait decided: %+v", fd)
	}
}

// TestBlockerWaitOnBlockedStart pins the notice on a start that waits for
// an open blocker: the start ignored as blocked, one blocker-wait notice
// keyed by the Doing entry, and no action-needed (nothing to do but wait).
func TestBlockerWaitOnBlockedStart(t *testing.T) {
	starts := map[run.Family][]string{run.TaskImplement: nil, run.TaskDiscuss: {"discuss"}}
	for family, labels := range starts {
		d := router().DecideAuthenticated(updated(t, task(5, 136, labels, "claude-opus")),
			route.State{Task: blockedBy(labels, "claude-opus")}, replay.Ledger{})
		expectFamily(t, d.Families[0], family, route.Ignore, route.ReasonBlocked)
		fd, ok := familyOf(d, run.VikunjaBlockerWait)
		if !ok {
			t.Fatalf("%s: no blocker-wait family in %+v", family, d)
		}
		expectFamily(t, fd, run.VikunjaBlockerWait, route.Act, route.ReasonBlocked)
		expectActions(t, fd, []string{blockerWait1}, map[string]string{blockerWait1: ""})
		if a := fd.Actions[0]; a.Value != "blocker-wait" || a.Detail != "1" {
			t.Errorf("notice %+v", a)
		}
		if d.Outcome != route.Act {
			t.Errorf("outcome %s, want act", d.Outcome)
		}
	}
}

// TestBlockerWaitKeyedByEntry pins that a card staying in Doing while
// its start waits (its row queued) keeps the entry's key (the outbox and
// the notice's marker post it once), and that coming back to Doing is a
// new key.
func TestBlockerWaitKeyedByEntry(t *testing.T) {
	r := router()
	ev := updated(t, task(5, 136, nil, "claude-opus"))
	st := route.State{Task: blockedBy(nil, "claude-opus")}
	cases := []struct {
		name string
		led  replay.Ledger
		key  string
	}{
		{"same entry", queuedRow(doingLedger(1, true)), blockerWait1},
		{"re-entry", doingLedger(1, false), "post-notice:vikunja/task/5:blocker-wait:2"},
	}
	for _, c := range cases {
		fd, ok := familyOf(r.DecideAuthenticated(ev, st, c.led), run.VikunjaBlockerWait)
		if !ok {
			t.Fatalf("%s: no blocker-wait family", c.name)
		}
		expectActions(t, fd, []string{c.key}, nil)
	}
}

// queuedRow is led with task 5's row queued.
func queuedRow(led replay.Ledger) replay.Ledger {
	led.Tasks = []replay.TaskStatus{{TaskID: 5, Status: route.StatusQueued}}
	return led
}

// TestBlockerWaitSkips pins the starts that get no blocker-wait notice:
// every blocker done (the run dispatches), and the starts skipped for a
// reason of their own even while blocked (no agent: its own notice;
// running; no-agent; a chain parent; not in Doing; staying in Doing with
// no start waiting).
func TestBlockerWaitSkips(t *testing.T) {
	unblocked := blockedBy(nil, "claude-opus")
	unblocked.Relations.BlockedBy[0].Done = true
	away := blockedBy(nil, "claude-opus")
	away.Buckets = []string{"To-Do"}
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusRunning}}}
	cases := []struct {
		name string
		task *event.Task
		led  replay.Ledger
		want route.Outcome
	}{
		{"blockers done", unblocked, replay.Ledger{}, route.Dispatch},
		{"no agent", blockedBy(nil), replay.Ledger{}, route.Ignore},
		{"running", blockedBy(nil, "claude-opus"), running, route.Ignore},
		{"no-agent", blockedBy([]string{"no-agent"}, "claude-opus"), replay.Ledger{}, route.Ignore},
		{"chain parent", blockedBy([]string{"chain"}, "claude-opus"), replay.Ledger{}, route.Ignore},
		{"not in Doing", away, replay.Ledger{}, route.Ignore},
		{"staying in Doing", blockedBy(nil, "claude-opus"), doingLedger(1, true), route.Ignore},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(updated(t, task(5, 136, c.task.Labels, c.task.Assignees...)),
				route.State{Task: c.task}, c.led)
			if fd := d.Families[0]; fd.Outcome != c.want || fd.Reason == route.ReasonBlocked {
				t.Fatalf("start %s/%q, want %s for another reason", fd.Outcome, fd.Reason, c.want)
			}
			expectNoBlockerWait(t, d)
		})
	}
}

// TestBlockerWaitSkipsLabelModeRuns pins that a blocked ops run, submitted
// at once with its pod waiting, gets no notice.
func TestBlockerWaitSkipsLabelModeRuns(t *testing.T) {
	tk := createdBy(opsOwner, hollingsworthID, opsLabel)
	tk.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: hollingsworthID}}
	d := opsRouter().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, []string{opsLabel}, "claude-opus"), opsOwner),
		route.State{Task: tk}, replay.Ledger{})
	expectFamily(t, d.Families[0], run.TaskImplement, route.Dispatch, "")
	expectNoBlockerWait(t, d)
}
