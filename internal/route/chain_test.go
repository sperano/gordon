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
// posts its closed notice, then marks itself done; a top-level one, a
// parent without the chain label or unread parents included, posts the
// notice and its row goes to review for the owner. No card is moved.
func TestChainCompleteClosesOnlyANestedChain(t *testing.T) {
	r := router()
	review := []string{"post-notice:vikunja/task/40:chain-done"}
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}},
		Doing: []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}}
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
			fd, ok := familyOf(d, run.VikunjaChain)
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
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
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
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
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
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: closed}, replay.Ledger{})
	if got := requeued(d); !slices.Equal(got, []int64{30}) {
		t.Fatalf("requeued %v, want the chain above", got)
	}
	above := &event.Task{ID: 30, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 40}, {ID: 42}}}}
	step := *closed
	step.Index = 1
	next := event.Task{ID: 42, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 2}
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

// TestChainPauseFollowsTheRow pins a chain the ledger last saw in Doing,
// dragged back to the backlog: it acts, writing nothing, while its row
// shows it under way, so its status goes back to the backlog; once the
// row is idle it is ignored. No in-progress label is read or taken off.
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
			led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: c.status}},
				Doing: []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}}
			d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: paused}, led)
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
// shows its start happened or waits (queued) holds the chain wherever its card is and
// whatever its labels; one whose row is idle, with an old in-progress
// label, does not: the next one starts.
func TestChainWaitsForASubtaskByItsRow(t *testing.T) {
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, ProjectID: 136, Labels: []string{"in progress"}, Buckets: []string{"To-Do"}, Index: 1}
	for _, status := range []string{route.StatusQueued, route.StatusRunning, route.StatusReview, route.StatusWaitingOnYou} {
		led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 41, Status: status}}}
		d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
		if fd, _ := familyOf(d, run.VikunjaChain); fd.Reason != route.ReasonChainWaiting || len(fd.Actions) != 0 {
			t.Errorf("subtask %s: chain %+v, want waiting with no action", status, fd)
		}
	}
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 41, Status: route.StatusBacklog}}}
	d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, led)
	if got, want := starts(d), []route.Start{{TaskID: 41, Agent: "claude-opus", Chain: 40}}; !slices.Equal(got, want) {
		t.Errorf("an idle subtask with an old in-progress label: started %v, want %v", got, want)
	}
	inDoing := sub
	inDoing.Buckets = []string{"Doing", "Review"}
	d = router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{inDoing}}, led)
	if got := starts(d); len(got) != 1 {
		t.Errorf("an idle subtask in Doing and Review: started %v, want its start: its bucket is not read", got)
	}
}

// TestChainStepsFromItsRow pins when a chain steps: while its row is
// under way, wherever its card is, or once a drag into Doing starts it;
// an idle row steps nothing, whatever its card, and a chain with no
// subtasks is not started by a drag.
func TestChainStepsFromItsRow(t *testing.T) {
	parent := func(bucket string) *event.Task {
		return &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain"}, Assignees: []string{"claude-opus"},
			Buckets: []string{bucket}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	}
	sub := event.Task{ID: 41, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 1}
	stayed := []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}
	row := func(status string, doing []route.DoingMark) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: status}}, Doing: doing}
	}
	cases := []struct {
		name    string
		tk      *event.Task
		subs    []event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		starts  int
		status  *route.StatusChange
	}{
		{"running, in the backlog", parent("To-Do"), []event.Task{sub}, row(route.StatusRunning, nil), route.Act, "", 1,
			&route.StatusChange{TaskID: 40, Status: route.StatusRunning, From: []string{route.StatusQueued, route.StatusRunning, route.StatusWaitingOnYou}}},
		{"idle, staying in Doing", parent("Doing"), []event.Task{sub}, row(route.StatusBacklog, stayed), route.Ignore,
			route.ReasonChainIdle, 0, nil},
		{"idle, in the backlog", parent("To-Do"), []event.Task{sub}, row(route.StatusBacklog, nil), route.Ignore,
			route.ReasonChainIdle, 0, nil},
		{"in review, staying in Doing", parent("Doing"), []event.Task{sub}, row(route.StatusReview, stayed), route.Ignore,
			route.ReasonChainIdle, 0, nil},
		{"dragged into Doing from review", parent("Doing"), []event.Task{sub}, row(route.StatusReview, nil), route.Act, "", 1,
			&route.StatusChange{TaskID: 40, Status: route.StatusRunning}},
		{"dragged into Doing with no subtasks", parent("Doing"), nil, row(route.StatusBacklog, nil), route.Ignore,
			route.ReasonChainNoTasks, 0, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: c.tk, Subtasks: c.subs}, c.led)
			fd, _ := familyOf(d, run.VikunjaChain)
			expectFamily(t, fd, run.VikunjaChain, c.outcome, c.reason)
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
