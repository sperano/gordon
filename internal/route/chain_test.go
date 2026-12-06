package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// completeChain is the state of chain parent 40 whose only subtask is
// done, with the given fresh parents.
func completeChain(parents []event.Task, read bool) route.State {
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}},
			Parents: []event.Related{{ID: 30, ProjectID: 136}}}}
	sub := event.Task{ID: 41, ProjectID: 136, Done: true, Buckets: []string{"Done"}, Index: 1}
	return route.State{Task: parent, Subtasks: []event.Task{sub}, Parents: parents, ParentsRead: read}
}

// TestChainCompleteClosesOnlyANestedChain pins how a complete chain ends:
// one that is a step of a chain above (a parent carries the chain label)
// posts its closed notice, then marks itself done, with no Review move; a
// top-level one, a parent without the chain label or unread parents
// included, posts the notice and moves to Review for the owner.
func TestChainCompleteClosesOnlyANestedChain(t *testing.T) {
	r := router()
	review := []string{"move-bucket:vikunja/task/40:Review", "post-notice:vikunja/task/40:chain-done"}
	cases := []struct {
		name string
		st   route.State
		want []string
	}{
		{"nested", completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true),
			[]string{"mark-done:vikunja/task/40", "post-notice:vikunja/task/40:chain-done:closed"}},
		{"plain parent", completeChain([]event.Task{{ID: 30, Labels: []string{"bug"}}}, true), review},
		{"no parent", completeChain(nil, true), review},
		{"parents unread", completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, false), review},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(updated(t, task(40, 136, []string{"chain"})), c.st, replay.Ledger{})
			fd, ok := familyOf(d, run.VikunjaChain)
			if !ok || fd.Outcome != route.Act || fd.Reason != route.ReasonChainComplete {
				t.Fatalf("chain family %+v (found %v), want act chain-complete", fd, ok)
			}
			if keys := replay.WriteKeys(d); !slices.Equal(keys, c.want) {
				t.Errorf("wrote %v, want %v", keys, c.want)
			}
		})
	}
}

// TestNestedChainClosesAfterItsNotice pins the order: the parent is marked
// done only once its chain-done notice landed, so a closed card always
// says why.
func TestNestedChainClosesAfterItsNotice(t *testing.T) {
	st := completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true)
	d := router().Decide(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
	fd, _ := familyOf(d, run.VikunjaChain)
	i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.MarkDone })
	if i < 0 || fd.Actions[i].After != "post-notice:vikunja/task/40:chain-done:closed" {
		t.Fatalf("actions %+v, want mark-done after the closed chain-done notice", fd.Actions)
	}
}

// TestClosedChainRedecisionWritesNoNotice pins that deciding the nested
// chain again once it is done writes nothing: no notice, no second close,
// no label (an old in-progress label stays).
func TestClosedChainRedecisionWritesNoNotice(t *testing.T) {
	st := completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true)
	st.Task.Done = true
	st.Task.Labels = append(st.Task.Labels, "in progress")
	d := router().Decide(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
	fd, ok := familyOf(d, run.VikunjaChain)
	if !ok || fd.Reason != route.ReasonTaskDone {
		t.Fatalf("chain family %+v (found %v), want task-done", fd, ok)
	}
	if fd.Outcome != route.Ignore || len(fd.Actions) != 0 {
		t.Errorf("chain %s %+v, want ignored with no action", fd.Outcome, fd.Actions)
	}
}

// TestClosedNestedChainRequeuesTheChainAbove pins the hand-off: the nested
// chain's own done update requeues its parent chain, which then starts
// its next subtask.
func TestClosedNestedChainRequeuesTheChainAbove(t *testing.T) {
	r := router()
	closed := completeChain(nil, false).Task
	closed.Done, closed.Labels, closed.Buckets = true, []string{"chain"}, []string{"Done"}
	d := r.Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: closed}, replay.Ledger{})
	if got := requeued(d); !slices.Equal(got, []int64{30}) {
		t.Fatalf("requeued %v, want the chain above", got)
	}
	above := &event.Task{ID: 30, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 40}, {ID: 42}}}}
	step := *closed
	step.Index = 1
	next := event.Task{ID: 42, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 2}
	d = r.Decide(synthetic(t, 30, 136, map[string]any{"requeue": "k", "depth": 1}),
		route.State{Task: above, Subtasks: []event.Task{step, next}}, replay.Ledger{})
	want := []string{"assign:vikunja/task/42:claude-opus", "move-bucket:vikunja/task/42:Doing",
		"post-notice:vikunja/task/30:chain-started:42", "sync-label:vikunja/task/42:auto-merge"}
	if keys := replay.WriteKeys(d); !slices.Equal(keys, want) {
		t.Errorf("the chain above wrote %v, want %v", keys, want)
	}
}

// TestChainPauseFollowsTheRow pins a chain dragged back to the backlog:
// it acts, writing nothing, while its row shows it under way, so its
// status goes back to the backlog; once the row is idle it is ignored.
// No in-progress label is read or taken off.
func TestChainPauseFollowsTheRow(t *testing.T) {
	paused := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"To-Do"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	cases := []struct {
		status  string
		outcome route.Outcome
		change  bool
	}{
		{route.StatusRunning, route.Act, true},
		{route.StatusWaitingOnYou, route.Act, true},
		{route.StatusQueued, route.Act, true},
		{route.StatusBacklog, route.Ignore, false},
		{"", route.Ignore, false},
	}
	for _, c := range cases {
		t.Run(c.status, func(t *testing.T) {
			led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: c.status}}}
			d := router().Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: paused}, led)
			fd, ok := familyOf(d, run.VikunjaChain)
			if !ok || fd.Outcome != c.outcome || fd.Reason != route.ReasonChainPaused || len(fd.Actions) != 0 {
				t.Fatalf("chain family %+v (found %v), want %s chain-paused with no action", fd, ok, c.outcome)
			}
			if got := d.StatusChange != nil && d.StatusChange.Status == route.StatusBacklog; got != c.change {
				t.Errorf("status change %+v, want backlog: %v", d.StatusChange, c.change)
			}
		})
	}
}

// TestChainWaitsForASubtaskByItsRow pins that an open subtask whose row
// shows its start happened holds the chain wherever its card is and
// whatever its labels; one whose row is idle, with an old in-progress
// label, does not: the next one starts.
func TestChainWaitsForASubtaskByItsRow(t *testing.T) {
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, ProjectID: 136, Labels: []string{"in progress"}, Buckets: []string{"To-Do"}, Index: 1}
	for _, status := range []string{route.StatusRunning, route.StatusReview, route.StatusWaitingOnYou} {
		led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 41, Status: status}}}
		d := router().Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
		if fd, _ := familyOf(d, run.VikunjaChain); fd.Reason != route.ReasonChainWaiting || len(fd.Actions) != 0 {
			t.Errorf("subtask %s: chain %+v, want waiting with no action", status, fd)
		}
	}
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 41, Status: route.StatusBacklog}}}
	d := router().Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
	if keys := replay.WriteKeys(d); !slices.Contains(keys, "move-bucket:vikunja/task/41:Doing") {
		t.Errorf("an idle subtask with an old in-progress label: wrote %v, want its start", keys)
	}
}
