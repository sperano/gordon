package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// blockerRequeue is the requeue of task 5 (project) that blocker 7 done
// asks for.
func blockerRequeue(t *testing.T, project int64) event.Delivery {
	return synthetic(t, 5, project, map[string]any{"requeue": "task/updated/7/x", "depth": 1, "blocker": 7})
}

// blockedBy is task 5 (project, agent claude-opus) blocked by rels.
func blockedBy(project int64, rels ...event.Related) *event.Task {
	tk := fresh(5, project, nil, "claude-opus")
	tk.Relations.BlockedBy = rels
	return tk
}

// blockerDoneKey is the notice key of blocker 7 done on task 5.
const blockerDoneKey = "post-notice:task/5:blocker-done:7"

// TestBlockerDoneNoticesAWaitingTask is the regression: a task whose run
// ended waiting on the owner before it was blocked, or one in the
// backlog, has no start waiting, so its last blocker getting done started
// nothing and said nothing. It now gets the blocker-done notice, keyed by
// the blocker, and still no run nor status change; a blocker in another
// configured project counts the same.
func TestBlockerDoneNoticesAWaitingTask(t *testing.T) {
	r := router()
	done := event.Related{ID: 7, ProjectID: 136, Done: true}
	cases := []struct {
		name    string
		project int64
		status  string
	}{
		{"waiting on you", 136, route.StatusWaitingOnYou},
		{"in the backlog", 136, route.StatusBacklog},
		{"its blocker in another project", 139, route.StatusWaitingOnYou},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(blockerRequeue(t, c.project), route.State{Task: blockedBy(c.project, done)},
				rowStatus(c.status))
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskImplement, route.Act, route.ReasonBlockerDone)
			if got := keys(fd.Actions); !slices.Equal(got, []string{blockerDoneKey}) {
				t.Errorf("actions %v, want the blocker-done notice", got)
			}
			if len(fd.Runs) != 0 || d.StatusChange != nil {
				t.Errorf("runs %+v, status change %+v: want none", fd.Runs, d.StatusChange)
			}
			again := r.DecideAuthenticated(blockerRequeue(t, c.project), route.State{Task: blockedBy(c.project, done)},
				rowStatus(c.status))
			if got := keys(again.Families[0].Actions); !slices.Equal(got, []string{blockerDoneKey}) {
				t.Errorf("the requeue decided again: actions %v, want the same notice key", got)
			}
		})
	}
}

// TestBlockerDoneNoticeOnlyWhenNothingBlocks pins every case that posts
// no blocker-done notice: a start waiting for its blockers starts, as it
// did; a blocker still open, a requeue naming no blocker or a blocker the
// fresh task does not hold done, a task done, archived, under way, in
// review, a chain parent (its chain moves on by itself), labelled
// no-agent or with no agent assignee (no start would run it) say nothing.
func TestBlockerDoneNoticeOnlyWhenNothingBlocks(t *testing.T) {
	r := router()
	done := event.Related{ID: 7, ProjectID: 136, Done: true}
	waiting := rowStatus(route.StatusWaitingOnYou)
	closed := blockedBy(136, done)
	closed.Done = true
	chain := blockedBy(136, done)
	chain.Labels = []string{"chain"}
	noAgent := blockedBy(136, done)
	noAgent.Labels = []string{"no-agent"}
	unassigned := blockedBy(136, done)
	unassigned.Assignees = nil
	archived := waiting
	archived.Archived = []int64{5}
	cases := []struct {
		name    string
		d       event.Delivery
		tk      *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"queued: the waiting start starts", blockerRequeue(t, 136), blockedBy(136, done),
			rowStatus(route.StatusQueued), route.Dispatch, ""},
		{"another blocker still open", blockerRequeue(t, 136),
			blockedBy(136, done, event.Related{ID: 8, ProjectID: 136}), waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"the fresh blocker is not done", blockerRequeue(t, 136), blockedBy(136, event.Related{ID: 7, ProjectID: 136}),
			waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"the blocker is no longer a blocker", blockerRequeue(t, 136),
			blockedBy(136, event.Related{ID: 9, ProjectID: 136, Done: true}), waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"a parent's requeue", synthetic(t, 5, 136, map[string]any{"requeue": "task/updated/7/x", "depth": 1}),
			blockedBy(136, done), waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"an update of the task itself", updated(t, task(5, 136, nil)), blockedBy(136, done), waiting,
			route.Ignore, route.ReasonNoStartWaiting},
		{"done", blockerRequeue(t, 136), closed, waiting, route.Ignore, route.ReasonTaskDone},
		{"archived", blockerRequeue(t, 136), blockedBy(136, done), archived, route.Ignore, route.ReasonNoStartWaiting},
		{"running", blockerRequeue(t, 136), blockedBy(136, done), rowStatus(route.StatusRunning),
			route.Ignore, route.ReasonNoStartWaiting},
		{"in review", blockerRequeue(t, 136), blockedBy(136, done), rowStatus(route.StatusReview),
			route.Ignore, route.ReasonNoStartWaiting},
		{"a chain parent", blockerRequeue(t, 136), chain, waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"labelled no-agent", blockerRequeue(t, 136), noAgent, waiting, route.Ignore, route.ReasonNoStartWaiting},
		{"no agent assignee", blockerRequeue(t, 136), unassigned, waiting, route.Ignore, route.ReasonNoStartWaiting},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(c.d, route.State{Task: c.tk}, c.led)
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskImplement, c.outcome, c.reason)
			if slices.Contains(keys(fd.Actions), blockerDoneKey) {
				t.Errorf("actions %v, want no blocker-done notice", keys(fd.Actions))
			}
		})
	}
}

// TestBlockerDoneNoticeOnAnOpsTask: a waiting ops task whose target
// covers its project gets the blocker-done notice like any other; one
// whose target is unknown or does not cover its project, which no start
// would run, says nothing.
func TestBlockerDoneNoticeOnAnOpsTask(t *testing.T) {
	const opsKey = "post-notice:task/5:blocker-done:8"
	cases := []struct {
		name    string
		tk      *event.Task
		outcome route.Outcome
		reason  string
		want    []string
	}{
		{"target covers the project", opsFresh(hollingsworthID, profile.TargetCluster),
			route.Act, route.ReasonBlockerDone, []string{opsKey}},
		{"target does not cover the project", opsFresh(vigieID, profile.TargetCluster),
			route.Ignore, route.ReasonNoStartWaiting, nil},
		{"no target", opsFresh(hollingsworthID, ""), route.Ignore, route.ReasonNoStartWaiting, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := synthetic(t, opsTask, c.tk.ProjectID,
				map[string]any{"requeue": "task/updated/8/x", "depth": 1, "blocker": doneBlockerID})
			d := opsRouter().DecideAuthenticated(req, route.State{Task: c.tk}, rowStatus(route.StatusWaitingOnYou))
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskImplement, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, c.want) {
				t.Errorf("actions %v, want %v", got, c.want)
			}
			if len(fd.Runs) != 0 || d.StatusChange != nil {
				t.Errorf("runs %+v, status change %+v: want none", fd.Runs, d.StatusChange)
			}
		})
	}
}

// TestBlockerRequeueNamesTheBlocker pins the requeues of a done task: each
// task it blocked names it as its Blocker, a parent's names none, and a
// parent it also blocked is requeued once, naming it.
func TestBlockerRequeueNamesTheBlocker(t *testing.T) {
	r := router()
	st := event.Task{ID: 5, ProjectID: 136, Done: true,
		Relations: event.Relations{Parents: []event.Related{{ID: 6, ProjectID: 136}, {ID: 7, ProjectID: 136}},
			Blocking: []event.Related{{ID: 8, ProjectID: 139}, {ID: 7, ProjectID: 136}}}}
	d := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: &st}, replay.Ledger{})
	want := []route.Requeue{{TaskID: 6, ProjectID: 136, Depth: 1}, {TaskID: 7, ProjectID: 136, Depth: 1, Blocker: 5},
		{TaskID: 8, ProjectID: 139, Depth: 1, Blocker: 5}}
	if !slices.Equal(d.Requeue, want) {
		t.Errorf("requeues %+v, want %+v", d.Requeue, want)
	}
	open := st
	open.Done = false
	d = r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: &open}, replay.Ledger{})
	if want := []route.Requeue{{TaskID: 6, ProjectID: 136, Depth: 1}, {TaskID: 7, ProjectID: 136, Depth: 1}}; !slices.Equal(d.Requeue, want) {
		t.Errorf("an open task's requeues %+v, want its parents' alone", d.Requeue)
	}
}
