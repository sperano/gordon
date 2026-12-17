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
	parent := &event.Task{ID: 40, GordonID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}},
		Parents: []event.Related{{ID: 30, ProjectID: 136}}}}
	sub := event.Task{ID: 41, GordonID: 41, ProjectID: 136, Done: true, Index: 1}
	return route.State{Task: parent, Subtasks: []event.Task{sub}, Parents: parents, ParentsRead: read}
}

// chainRunning is a ledger in which chain 40 is under way (its row
// running), with the other rows given.
func chainRunning(rows ...replay.TaskStatus) replay.Ledger {
	return replay.Ledger{Tasks: append([]replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}}, rows...)}
}

// TestChainCompleteClosesOnlyANestedChain pins how a complete chain ends:
// one that is a step of a chain above (a parent carries the chain label)
// posts its closed notice, then marks itself done; a top-level one, a
// parent without the chain label or unread parents included, posts the
// notice and its row goes to review for the owner. No card is moved.
func TestChainCompleteClosesOnlyANestedChain(t *testing.T) {
	r := router()
	review := []string{"post-notice:vikunja/task/40:chain-done"}
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}}}
	cases := []struct {
		name   string
		st     route.State
		want   []string
		status string
	}{
		{"nested", completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true),
			[]string{"mark-done:vikunja/task/40", "post-notice:vikunja/task/40:chain-done:closed"}, ""},
		{"plain parent", completeChain([]event.Task{{ID: 30, Labels: []string{"bug"}}}, true), review, route.StatusReview},
		{"no parent", completeChain(nil, true), review, route.StatusReview},
		{"parents unread", completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, false), review, route.StatusReview},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), c.st, running)
			fd, ok := familyOf(d, run.TaskChain)
			if !ok || fd.Outcome != route.Act || fd.Reason != route.ReasonChainComplete {
				t.Fatalf("chain family %+v (found %v), want act chain-complete", fd, ok)
			}
			if keys := replay.WriteKeys(d); !slices.Equal(keys, c.want) {
				t.Errorf("wrote %v, want %v", keys, c.want)
			}
			var want *route.StatusChange
			if c.status != "" {
				want = &route.StatusChange{TaskID: 40, Status: c.status,
					From: []string{route.StatusQueued, route.StatusRunning, route.StatusWaitingOnYou}, Seed: d.StatusChange.Seed}
			}
			expectChange(t, d.StatusChange, want)
		})
	}
}

// TestNestedChainClosesAfterItsNotice pins the order: the parent is marked
// done only once its chain-done notice landed, so a closed card always
// says why.
func TestNestedChainClosesAfterItsNotice(t *testing.T) {
	st := completeChain([]event.Task{{ID: 30, Labels: []string{"chain"}}}, true)
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, chainRunning())
	fd, _ := familyOf(d, run.TaskChain)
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
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
	fd, ok := familyOf(d, run.TaskChain)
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
	closed.Done, closed.Labels = true, []string{"chain"}
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: closed}, replay.Ledger{})
	if got := requeued(d); !slices.Equal(got, []int64{30}) {
		t.Fatalf("requeued %v, want the chain above", got)
	}
	above := &event.Task{ID: 30, GordonID: 30, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 40}, {ID: 42}}}}
	step := *closed
	step.Index = 1
	next := event.Task{ID: 42, GordonID: 42, ProjectID: 136, Index: 2}
	d = r.DecideAuthenticated(synthetic(t, 30, 136, map[string]any{"requeue": "k", "depth": 1}),
		route.State{Task: above, Subtasks: []event.Task{step, next}},
		replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 30, Status: route.StatusRunning}}})
	want := []route.Start{{TaskID: 42, Agent: "claude-opus", Chain: 30}}
	if got := starts(d); !slices.Equal(got, want) {
		t.Errorf("the chain above started %v, want %v", got, want)
	}
	if keys := replay.WriteKeys(d); len(keys) != 0 {
		t.Errorf("the chain above wrote %v, want only the start command", keys)
	}
}

// starts are the start commands the decision's families ask for.
func starts(d route.Decision) []route.Start {
	out := []route.Start{}
	for _, fd := range d.Families {
		out = append(out, fd.Starts...)
	}
	return out
}

// TestChainWaitsForASubtaskByItsRow pins that an open subtask whose row
// shows its start happened or waits (queued) holds the chain whatever its
// labels; one whose row is idle, with an old in-progress
// label, does not: the next one starts.
func TestChainWaitsForASubtaskByItsRow(t *testing.T) {
	parent := &event.Task{ID: 40, GordonID: 40, ProjectID: 136, Labels: []string{"chain"}, Assignees: []string{"claude-opus"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, GordonID: 41, ProjectID: 136, Labels: []string{"in progress"}, Index: 1}
	for _, status := range []string{route.StatusQueued, route.StatusRunning, route.StatusReview, route.StatusWaitingOnYou} {
		led := chainRunning(replay.TaskStatus{TaskID: 41, Status: status})
		d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
		if fd, _ := familyOf(d, run.TaskChain); fd.Reason != route.ReasonChainWaiting || len(fd.Actions) != 0 {
			t.Errorf("subtask %s: chain %+v, want waiting with no action", status, fd)
		}
	}
	led := chainRunning(replay.TaskStatus{TaskID: 41, Status: route.StatusBacklog})
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
	if got, want := starts(d), []route.Start{{TaskID: 41, Agent: "claude-opus", Chain: 40}}; !slices.Equal(got, want) {
		t.Errorf("an idle subtask with an old in-progress label: started %v, want %v", got, want)
	}
}

// TestChainStepsFromItsRow pins when a chain steps: while its row is
// under way (queued, running or waiting on the owner); an idle or
// in-review row steps nothing, and a chain under way with no subtasks
// writes nothing and is ignored.
func TestChainStepsFromItsRow(t *testing.T) {
	parent := &event.Task{ID: 40, GordonID: 40, ProjectID: 136, Labels: []string{"chain"}, Assignees: []string{"claude-opus"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, GordonID: 41, ProjectID: 136, Index: 1}
	row := func(status string) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: status}}}
	}
	underWay := []string{route.StatusQueued, route.StatusRunning, route.StatusWaitingOnYou}
	cases := []struct {
		name    string
		subs    []event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		starts  int
		status  *route.StatusChange
	}{
		{"running", []event.Task{sub}, row(route.StatusRunning), route.Act, "", 1,
			&route.StatusChange{TaskID: 40, Status: route.StatusRunning, From: underWay}},
		{"queued", []event.Task{sub}, row(route.StatusQueued), route.Act, "", 1,
			&route.StatusChange{TaskID: 40, Status: route.StatusRunning, From: underWay}},
		{"waiting on the owner", []event.Task{sub}, row(route.StatusWaitingOnYou), route.Act, "", 1,
			&route.StatusChange{TaskID: 40, Status: route.StatusRunning, From: underWay}},
		{"idle", []event.Task{sub}, row(route.StatusBacklog), route.Ignore, route.ReasonChainIdle, 0, nil},
		{"no row", []event.Task{sub}, replay.Ledger{}, route.Ignore, route.ReasonChainIdle, 0, nil},
		{"in review", []event.Task{sub}, row(route.StatusReview), route.Ignore, route.ReasonChainIdle, 0, nil},
		{"running with no subtasks", nil, row(route.StatusRunning), route.Ignore, route.ReasonChainNoTasks, 0, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: c.subs}, c.led)
			fd, _ := familyOf(d, run.TaskChain)
			expectFamily(t, fd, run.TaskChain, c.outcome, c.reason)
			if len(fd.Starts) != c.starts {
				t.Errorf("starts %v, want %d", fd.Starts, c.starts)
			}
			if c.status != nil {
				c.status.Seed = d.StatusChange.Seed
			}
			expectChange(t, d.StatusChange, c.status)
		})
	}
}
