package route_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func synthetic(t *testing.T, id, project int64, s map[string]any) event.Delivery {
	return signed(t, event.SourceVikunja, nil, map[string]any{"event_name": "task.updated",
		"data": map[string]any{"task": map[string]any{"id": id, "project_id": project}, "gordon": s}})
}

func requeued(d route.Decision) []int64 {
	var out []int64
	for _, q := range d.Requeue {
		out = append(out, q.TaskID)
	}
	return out
}

// TestRequeueDepth pins the fan-out bound: a webhook requeues parents and,
// when done, the tasks it blocked; a requeued decision only its parents;
// one at MaxRequeueDepth (and every reconciliation) nothing, so a cycle
// of relations cannot loop.
func TestRequeueDepth(t *testing.T) {
	r := router()
	st := event.Task{ID: 5, ProjectID: 136, Done: true, Buckets: []string{"Done"},
		Relations: event.Relations{Parents: []event.Related{{ID: 7, ProjectID: 136}},
			Blocking: []event.Related{{ID: 8, ProjectID: 139}, {ID: 7, ProjectID: 136}}}}
	cases := []struct {
		name string
		d    event.Delivery
		want []int64
	}{
		{"webhook", updated(t, task(5, 136, nil)), []int64{7, 8}},
		{"depth 1", synthetic(t, 5, 136, map[string]any{"requeue": "k", "depth": 1}), []int64{7}},
		{"depth 2", synthetic(t, 5, 136, map[string]any{"requeue": "k", "depth": route.MaxRequeueDepth}), nil},
		{"reconcile", synthetic(t, 5, 136, map[string]any{"reconcile": "x", "depth": route.MaxRequeueDepth}), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(c.d, route.State{Task: &st}, replay.Ledger{})
			if got := requeued(d); !slices.Equal(got, c.want) {
				t.Errorf("requeued %v, want %v", got, c.want)
			}
			for _, q := range d.Requeue {
				if q.Depth != depthOf(t, c.d)+1 {
					t.Errorf("requeue of %d at depth %d", q.TaskID, q.Depth)
				}
			}
		})
	}
	open := st
	open.Done = false
	if got := requeued(r.Decide(updated(t, task(5, 136, nil)), route.State{Task: &open}, replay.Ledger{})); !slices.Equal(got, []int64{7}) {
		t.Errorf("an open task requeued %v, want only its parent", got)
	}
}

func depthOf(t *testing.T, d event.Delivery) int {
	t.Helper()
	ev, err := event.Parse(d)
	if err != nil {
		t.Fatalf("parsing the fixture delivery: %v", err)
	}
	if s := ev.Vikunja.Synthetic; s != nil {
		return s.Depth
	}
	return 0
}

// TestDragCancelIsAMoveOutOfDoing pins that a cancel is a card the
// ledger last saw in Doing, now in the backlog and in no Doing bucket:
// one in both (two views), one never seen in Doing (a run a command
// started) and a done one stop nothing. The in-progress label's removal
// is written whether the task carries it or not.
func TestDragCancelIsAMoveOutOfDoing(t *testing.T) {
	r := router()
	runName := "vik-5-sillage-impl-opus"
	live := route.RunRecord{Name: runName, Active: true, Exists: true, Family: run.VikunjaImplement, TaskID: 5}
	wasInDoing := []route.DoingMark{{TaskID: 5, Entry: 1, InDoing: true}}
	led := replay.Ledger{Runs: []route.RunRecord{live}, Doing: wasInDoing}
	backlog := &event.Task{ID: 5, ProjectID: 136, Assignees: []string{"claude-opus"}, Buckets: []string{"To-Do"}}
	cases := []struct {
		name string
		tk   *event.Task
		led  replay.Ledger
	}{
		{"still in Doing in another view", &event.Task{ID: 5, ProjectID: 136, Assignees: []string{"claude-opus"},
			Buckets: []string{"To-Do", "Doing"}}, led},
		{"never seen in Doing", backlog, replay.Ledger{Runs: []route.RunRecord{live}}},
		{"already seen out of Doing", backlog, replay.Ledger{Runs: []route.RunRecord{live}, Doing: []route.DoingMark{{TaskID: 5, Entry: 1}}}},
		{"done", &event.Task{ID: 5, ProjectID: 136, Done: true, Buckets: []string{"To-Do"}}, led},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if fd, ok := familyOf(r.Decide(updated(t, task(5, 136, nil)), route.State{Task: c.tk}, c.led), run.VikunjaDragCancel); ok {
				t.Fatalf("cancelled: %+v", fd)
			}
		})
	}
	d := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: backlog}, led)
	fd, _ := familyOf(d, run.VikunjaDragCancel)
	expectFamily(t, fd, run.VikunjaDragCancel, route.Act, "")
	want := []string{"cancel-run:vikunja/task/5", "remove-label:vikunja/task/5:in progress", "post-notice:vikunja/task/5:stop:" + runName}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	if fd.Actions[0].Detail != runName || fd.Actions[1].After != fd.Actions[0].Key || fd.Actions[2].After != fd.Actions[1].Key {
		t.Errorf("actions %+v: want the run cancelled, then the label, then the notice", fd.Actions)
	}
	if d.StatusChange == nil || d.StatusChange.Status != route.StatusBacklog {
		t.Errorf("status change %+v, want backlog", d.StatusChange)
	}
}

// TestDragCancelFromTheRow pins the drag-cancel's refusals: a task in
// review is finished, not stopped (its pr open label is not read); one
// with no live run stops nothing, and drops a start still waiting for its
// blockers (queued) back to the backlog.
func TestDragCancelFromTheRow(t *testing.T) {
	r := router()
	live := route.RunRecord{Name: "vik-5-sillage-impl-opus", Active: true, Exists: true, Family: run.VikunjaImplement, TaskID: 5}
	wasInDoing := []route.DoingMark{{TaskID: 5, Entry: 1, InDoing: true}}
	backlog := &event.Task{ID: 5, ProjectID: 136, Labels: []string{"pr open"}, Assignees: []string{"claude-opus"}, Buckets: []string{"To-Do"}}
	cases := []struct {
		name    string
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		status  *route.StatusChange
	}{
		{"in review", replay.Ledger{Runs: []route.RunRecord{live}, Doing: wasInDoing,
			Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusReview}}}, route.Ignore, route.ReasonPROpen, nil},
		{"pr open label, running", replay.Ledger{Runs: []route.RunRecord{live}, Doing: wasInDoing,
			Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusRunning}}}, route.Act, "",
			&route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: route.OpenStatuses}},
		{"no live run", replay.Ledger{Doing: wasInDoing, Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusWaitingOnYou}}},
			route.Ignore, route.ReasonNoLiveAgent, &route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: []string{route.StatusQueued}}},
		{"a start waiting for its blockers", replay.Ledger{Doing: wasInDoing, Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusQueued}}},
			route.Ignore, route.ReasonNoLiveAgent, &route.StatusChange{TaskID: 5, Status: route.StatusBacklog, From: []string{route.StatusQueued}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: backlog}, c.led)
			fd, _ := familyOf(d, run.VikunjaDragCancel)
			expectFamily(t, fd, run.VikunjaDragCancel, c.outcome, c.reason)
			if c.outcome != route.Act && len(fd.Actions) != 0 {
				t.Errorf("actions %v, want none", keys(fd.Actions))
			}
			got := d.StatusChange
			if got != nil {
				g := *got
				g.Seed = nil
				got = &g
			}
			if !reflect.DeepEqual(got, c.status) {
				t.Errorf("status change %+v, want %+v", got, c.status)
			}
		})
	}
}

// TestDoneCloses pins the close a task marked done sends: its live agent
// runs cancelled, then the in-progress and action-needed labels taken off
// while it is still done, whatever labels it carries.
func TestDoneCloses(t *testing.T) {
	r := router()
	done := &event.Task{ID: 5, ProjectID: 136, Done: true, Buckets: []string{"Done"}}
	d := r.Decide(updated(t, task(5, 136, nil)), route.State{Task: done}, replay.Ledger{})
	fd, _ := familyOf(d, run.VikunjaDoneCleanup)
	expectFamily(t, fd, run.VikunjaDoneCleanup, route.Act, "")
	want := []string{"remove-label:vikunja/task/5:in progress", "remove-label:vikunja/task/5:action-needed"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	for _, a := range fd.Actions {
		if a.Detail != route.DetailIfDone || a.After != "" {
			t.Errorf("%s: detail %q after %q, want if-done and nothing to wait for", a.Key, a.Detail, a.After)
		}
	}

	live := route.RunRecord{Name: "vik-5-sillage-impl-opus", Active: true, Exists: true, Family: run.VikunjaImplement, TaskID: 5}
	d = r.Decide(updated(t, task(5, 136, nil)), route.State{Task: done}, replay.Ledger{Runs: []route.RunRecord{live}})
	fd, _ = familyOf(d, run.VikunjaDoneCleanup)
	want = append([]string{"cancel-run:vikunja/task/5"}, want...)
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("with a live run: actions %v, want %v", got, want)
	}
	if fd.Actions[0].Detail != live.Name || fd.Actions[1].After != fd.Actions[0].Key || fd.Actions[2].After != fd.Actions[0].Key {
		t.Errorf("actions %+v: want the run cancelled, then each label", fd.Actions)
	}
	if _, ok := familyOf(r.Decide(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil, "claude-opus")},
		replay.Ledger{}), run.VikunjaDoneCleanup); ok {
		t.Error("an open task was closed")
	}
}

// TestChainRedecisionConverges pins that deciding a chain again after its
// writes landed (the subtask assigned and in Doing) writes nothing more:
// Gordon's own task.updated events end there. The same chain before the
// subtask started writes its start.
func TestChainRedecisionConverges(t *testing.T) {
	r := router()
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, ProjectID: 136, Assignees: []string{"claude-opus"}, Buckets: []string{"Doing"}, Index: 1}
	d := r.Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}}, replay.Ledger{})
	if keys := replay.WriteKeys(d); len(keys) != 0 {
		t.Errorf("a second decision wrote %v", keys)
	}
	unstarted := event.Task{ID: 41, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 1}
	d = r.Decide(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{unstarted}}, replay.Ledger{})
	want := []string{"assign:vikunja/task/41:claude-opus", "move-bucket:vikunja/task/41:Doing",
		"post-notice:vikunja/task/40:chain-started:41", "sync-label:vikunja/task/41:auto-merge"}
	if keys := replay.WriteKeys(d); !slices.Equal(keys, want) {
		t.Errorf("the unstarted chain wrote %v, want %v", keys, want)
	}
}

// chainStartedComment is Gordon's trusted chain-started notice for sub.
func chainStartedComment(sub int64) event.TaskComment {
	return event.TaskComment{ID: 1, Author: "gordon", Body: `<p>NEXT UP IN THE CHAIN: <a href="https://vikunja.spe.quebec/tasks/` +
		itoa(sub) + `">#` + itoa(sub) + `</a>.</p><!-- kelos:chain-started -->`}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// TestChainStoppedSubtaskHoldsWhileBlocked pins that a subtask the chain
// started and the owner stopped holds the chain even once it is blocked:
// the next subtask does not start past it.
func TestChainStoppedSubtaskHoldsWhileBlocked(t *testing.T) {
	r := router()
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}, {ID: 42}}}}
	stopped := event.Task{ID: 41, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 1,
		Relations: event.Relations{BlockedBy: []event.Related{{ID: 99, ProjectID: 136}}}}
	next := event.Task{ID: 42, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 2}
	st := route.State{Task: parent, Subtasks: []event.Task{stopped, next}, Comments: []event.TaskComment{chainStartedComment(41)}}
	d := r.Decide(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
	want := []string{"post-notice:vikunja/task/40:chain-stopped:41"}
	if keys := replay.WriteKeys(d); !slices.Equal(keys, want) {
		t.Errorf("wrote %v, want %v", keys, want)
	}
}

// TestChainTaskReadsOnlyAStepping pins which chain parents get their
// subtasks read: only one the chain steps through (Doing, open, unheld,
// unblocked), never a done, paused, held or blocked one.
func TestChainTaskReadsOnlyAStepping(t *testing.T) {
	r := router()
	base := event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain"}, Buckets: []string{"Doing"}}
	cases := []struct {
		name string
		edit func(*event.Task)
		want bool
	}{
		{"stepping", func(*event.Task) {}, true},
		{"no chain label", func(t *event.Task) { t.Labels = nil }, false},
		{"done", func(t *event.Task) { t.Done = true }, false},
		{"paused", func(t *event.Task) { t.Buckets = []string{"To-Do"} }, false},
		{"discuss", func(t *event.Task) { t.Labels = append(t.Labels, "discuss") }, false},
		{"no-agent", func(t *event.Task) { t.Labels = append(t.Labels, "no-agent") }, false},
		{"blocked", func(t *event.Task) { t.Relations.BlockedBy = []event.Related{{ID: 9}} }, false},
	}
	for _, c := range cases {
		tk := base
		tk.Labels = slices.Clone(base.Labels)
		c.edit(&tk)
		if got := r.ChainTask(tk); got != c.want {
			t.Errorf("%s: ChainTask = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestUnconfiguredBlockerDoneRequeues pins that a blocker done in an
// unconfigured project is read and requeues the configured tasks it
// blocked, while an open one there is neither read nor requeued.
func TestUnconfiguredBlockerDoneRequeues(t *testing.T) {
	r := router()
	sent := task(5, 99, nil)
	sent["done"] = true
	ev, err := event.Parse(updated(t, sent))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Reads(ev); got != (route.Reads{Task: 5}) {
		t.Errorf("reads %+v, want the done task alone", got)
	}
	fresh := &event.Task{ID: 5, ProjectID: 99, Done: true,
		Relations: event.Relations{Blocking: []event.Related{{ID: 8, ProjectID: 136}, {ID: 9, ProjectID: 98}}}}
	d := r.Decide(updated(t, sent), route.State{Task: fresh}, replay.Ledger{})
	expect(t, d, route.Ignore, route.ReasonProjectNotConfigured)
	if got := requeued(d); !slices.Equal(got, []int64{8}) {
		t.Errorf("requeued %v, want the configured task it blocked", got)
	}
	open, err := event.Parse(updated(t, task(5, 99, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Reads(open); got != (route.Reads{}) {
		t.Errorf("an open unconfigured task reads %+v, want nothing", got)
	}
	if got := requeued(r.Decide(updated(t, task(5, 99, nil)), route.State{}, replay.Ledger{})); got != nil {
		t.Errorf("an unread unconfigured task requeued %v", got)
	}
}

// familyOf finds the decision's family f.
func familyOf(d route.Decision, f run.Family) (route.FamilyDecision, bool) {
	for _, fd := range d.Families {
		if fd.Family == f {
			return fd, true
		}
	}
	return route.FamilyDecision{}, false
}
