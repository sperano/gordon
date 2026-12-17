package route_test

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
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
			d := r.DecideAuthenticated(c.d, route.State{Task: &st}, replay.Ledger{})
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
	if got := requeued(r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: &open}, replay.Ledger{})); !slices.Equal(got, []int64{7}) {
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

// TestDoneCloses pins the close a task marked done sends: its live agent
// runs cancelled, and nothing for a done task with none (no label of
// Gordon's state to take off, whatever it carries).
func TestDoneCloses(t *testing.T) {
	r := router()
	done := &event.Task{ID: 5, ProjectID: 136, Done: true, Labels: []string{"in progress", "action-needed"}, Buckets: []string{"Done"}}
	d := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: done}, replay.Ledger{})
	if fd, ok := familyOf(d, run.VikunjaDoneCleanup); ok {
		t.Fatalf("a done task with no live run closed: %+v", fd)
	}
	if keys := replay.WriteKeys(d); slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, "remove-label:") }) {
		t.Fatalf("a done task's decision removed labels: %v", keys)
	}

	live := route.RunRecord{Name: "vik-5-sillage-impl-opus", Active: true, Exists: true, Family: run.TaskImplement, TaskID: 5}
	d = r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: done}, replay.Ledger{Runs: []route.RunRecord{live}})
	fd, _ := familyOf(d, run.VikunjaDoneCleanup)
	expectFamily(t, fd, run.VikunjaDoneCleanup, route.Act, "")
	want := []action.Action{{Key: "cancel-run:vikunja/task/5", Kind: action.CancelRun, Target: action.VikunjaTask(5), Detail: live.Name}}
	if !reflect.DeepEqual(fd.Actions, want) {
		t.Fatalf("with a live run: actions %+v, want %+v", fd.Actions, want)
	}
	if _, ok := familyOf(r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: fresh(5, 136, nil, "claude-opus")},
		replay.Ledger{Runs: []route.RunRecord{live}}), run.VikunjaDoneCleanup); ok {
		t.Error("an open task was closed")
	}
}

// TestChainRedecisionConverges pins that deciding a chain again after its
// start landed (the subtask's row running, as its start command made it)
// writes and starts nothing more: Gordon's own task.updated events end
// there. The same chain before the subtask started starts it.
func TestChainRedecisionConverges(t *testing.T) {
	r := router()
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}}}}
	sub := event.Task{ID: 41, ProjectID: 136, Assignees: []string{"claude-opus"}, Buckets: []string{"To-Do"}, Index: 1}
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}, {TaskID: 41, Status: route.StatusRunning}},
		Doing: []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}}
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{sub}, Comments: []event.TaskComment{chainStartedComment(41)}}, led)
	if keys := replay.WriteKeys(d); len(keys) != 0 || len(starts(d)) != 0 || d.StatusChange != nil {
		t.Errorf("a second decision wrote %v, started %v, changed %+v", keys, starts(d), d.StatusChange)
	}
	led.Tasks = led.Tasks[:1]
	unstarted := event.Task{ID: 41, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 1}
	d = r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), route.State{Task: parent, Subtasks: []event.Task{unstarted}}, led)
	if got, want := starts(d), []route.Start{{TaskID: 41, Agent: "claude-opus", Chain: 40}}; !slices.Equal(got, want) {
		t.Errorf("the unstarted chain started %v, want %v", got, want)
	}
	if keys := replay.WriteKeys(d); len(keys) != 0 {
		t.Errorf("the unstarted chain wrote %v, want only its start command", keys)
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
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, replay.Ledger{})
	want := []string{"post-notice:vikunja/task/40:chain-stopped:41"}
	if keys := replay.WriteKeys(d); !slices.Equal(keys, want) {
		t.Errorf("wrote %v, want %v", keys, want)
	}
}

// TestChainWaitsForAnAnnouncedBlockedSubtask pins that a subtask whose
// chain start was announced while it waits for its blockers (its row
// queued) holds the chain as in flight: no stop notice, and the next
// subtask does not start past it.
func TestChainWaitsForAnAnnouncedBlockedSubtask(t *testing.T) {
	r := router()
	parent := &event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain", "in progress"}, Assignees: []string{"claude-opus"},
		Buckets: []string{"Doing"}, Relations: event.Relations{Subtasks: []event.Related{{ID: 41}, {ID: 42}}}}
	waiting := event.Task{ID: 41, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 1,
		Relations: event.Relations{BlockedBy: []event.Related{{ID: 99, ProjectID: 136}}}}
	next := event.Task{ID: 42, ProjectID: 136, Buckets: []string{"To-Do"}, Index: 2}
	st := route.State{Task: parent, Subtasks: []event.Task{waiting, next}, Comments: []event.TaskComment{chainStartedComment(41)}}
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: route.StatusRunning}, {TaskID: 41, Status: route.StatusQueued}}}
	d := r.DecideAuthenticated(updated(t, task(40, 136, []string{"chain"})), st, led)
	fd, ok := familyOf(d, run.VikunjaChain)
	if !ok || fd.Reason != route.ReasonChainWaiting {
		t.Errorf("chain %+v (found %v), want chain-waiting", fd, ok)
	}
	if keys := replay.WriteKeys(d); len(keys) != 0 || len(starts(d)) != 0 {
		t.Errorf("wrote %v, started %v, want nothing", keys, starts(d))
	}
}

// TestChainTaskReadsOnlyAStepping pins which chain parents get their
// subtasks read: one the chain steps through (its row under way, or a
// drag into Doing starting it; open, unheld, unblocked), or an open one
// whose subtasks are all done (it may close) whatever its row, blockers,
// and discuss or no-agent label; never one without the chain label, nor
// a done one, nor, until its subtasks are all done, an idle, paused,
// blocked, or discuss- or no-agent-labelled one.
func TestChainTaskReadsOnlyAStepping(t *testing.T) {
	r := router()
	base := event.Task{ID: 40, ProjectID: 136, Labels: []string{"chain"}, Buckets: []string{"To-Do"}}
	row := func(status string) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 40, Status: status}}}
	}
	inDoing := func(status string) replay.Ledger {
		led := row(status)
		led.Doing = []route.DoingMark{{TaskID: 40, Entry: 1, InDoing: true}}
		return led
	}
	doing := func(t *event.Task) { t.Buckets = []string{"Doing"} }
	// complete gives the parent two subtasks, both done, then applies edit.
	complete := func(edit func(*event.Task)) func(*event.Task) {
		return func(t *event.Task) {
			t.Relations.Subtasks = []event.Related{{ID: 41, Done: true}, {ID: 42, Done: true}}
			if edit != nil {
				edit(t)
			}
		}
	}
	cases := []struct {
		name string
		edit func(*event.Task)
		led  replay.Ledger
		want bool
	}{
		{"running", func(*event.Task) {}, row(route.StatusRunning), true},
		{"queued", func(*event.Task) {}, row(route.StatusQueued), true},
		{"held for the owner", func(*event.Task) {}, row(route.StatusWaitingOnYou), true},
		{"idle", func(*event.Task) {}, row(route.StatusBacklog), false},
		{"in review", func(*event.Task) {}, row(route.StatusReview), false},
		{"no row", func(*event.Task) {}, replay.Ledger{}, false},
		{"dragged into Doing", doing, row(route.StatusBacklog), true},
		{"staying in Doing, idle", doing, inDoing(route.StatusBacklog), false},
		{"dragged back to the backlog", func(*event.Task) {}, inDoing(route.StatusRunning), false},
		{"no chain label", func(t *event.Task) { t.Labels = nil }, row(route.StatusRunning), false},
		{"done", func(t *event.Task) { t.Done = true }, row(route.StatusRunning), false},
		{"discuss", func(t *event.Task) { t.Labels = append(t.Labels, "discuss") }, row(route.StatusRunning), false},
		{"no-agent", func(t *event.Task) { t.Labels = append(t.Labels, "no-agent") }, row(route.StatusRunning), false},
		{"blocked", func(t *event.Task) { t.Relations.BlockedBy = []event.Related{{ID: 9}} }, row(route.StatusRunning), false},
		{"complete, idle", complete(nil), row(route.StatusBacklog), true},
		{"complete, in review", complete(nil), row(route.StatusReview), true},
		{"complete, no row", complete(nil), replay.Ledger{}, true},
		{"complete, discuss", complete(func(t *event.Task) { t.Labels = append(t.Labels, "discuss") }),
			row(route.StatusRunning), true},
		{"complete, no-agent", complete(func(t *event.Task) { t.Labels = append(t.Labels, "no-agent") }),
			row(route.StatusRunning), true},
		{"complete, blocked", complete(func(t *event.Task) { t.Relations.BlockedBy = []event.Related{{ID: 9}} }),
			row(route.StatusRunning), true},
		{"complete, done", complete(func(t *event.Task) { t.Done = true }), row(route.StatusRunning), false},
		{"complete, no chain label", complete(func(t *event.Task) { t.Labels = nil }), row(route.StatusRunning), false},
		{"one subtask open, idle", func(t *event.Task) {
			t.Relations.Subtasks = []event.Related{{ID: 41, Done: true}, {ID: 42}}
		}, row(route.StatusBacklog), false},
	}
	for _, c := range cases {
		tk := base
		tk.Labels = slices.Clone(base.Labels)
		c.edit(&tk)
		if got := r.ChainTask(tk, c.led); got != c.want {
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
	d := r.DecideAuthenticated(updated(t, sent), route.State{Task: fresh}, replay.Ledger{})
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
	if got := requeued(r.DecideAuthenticated(updated(t, task(5, 99, nil)), route.State{}, replay.Ledger{})); got != nil {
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
