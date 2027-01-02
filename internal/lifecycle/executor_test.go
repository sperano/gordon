package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

var ctx = context.Background()

const runName = "grdn-5-hollingsworth-impl-opus"

func startRun() runs {
	return runs{runName: {Name: runName, Family: run.TaskImplement, Model: "claude-opus-5-5[1m]", Effort: "medium",
		TaskUID: "u-1", Identity: run.Identity{Family: run.TaskImplement, TaskID: 5}}}
}

func labels(t Task) []string {
	var out []string
	for _, l := range t.Labels {
		out = append(out, l.Title)
	}
	return out
}

// TestMarkedCommentDoesNotSuppress: a comment carrying the notice's
// action marker or a legacy start marker, the owner's or the start
// notice the legacy init container posted as Gordon's user, is no notice
// Gordon recorded: the start notice is recorded.
func TestMarkedCommentDoesNotSuppress(t *testing.T) {
	for _, author := range []string{"eric", gordon} {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		ex := executor(f, startRun())
		a := action.Notice(action.Task(5), notice.Start, runName)
		f.seed(5, Comment{ID: 1, Author: User{Username: author},
			Comment: "<p>x</p><!-- gordon:action=" + a.Key + " --><!-- kelos:start task=" + runName + " -->"})
		if applied, err := ex.Recover(ctx, a); err != nil || applied {
			t.Fatalf("%s: Recover = %v, %v, want not applied", author, applied, err)
		}
		if err := ex.Execute(ctx, a); err != nil || len(f.posts(5)) != 2 {
			t.Fatalf("%s: Execute = %v, %d comments, want Gordon's notice posted", author, err, len(f.posts(5)))
		}
	}
}

// TestFollowUpStartIsOneComment: a follow-up's start notice is a new
// comment, carrying no marker, and it is posted once.
func TestFollowUpStartIsOneComment(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	name := "grdn-5-hollingsworth-followup-cmt9"
	ex := executor(f, runs{name: {Name: name, Family: run.TaskFollowUp,
		Identity: run.Identity{Family: run.TaskFollowUp, TaskID: 5, CommentID: 9}}})
	a := action.Notice(action.Task(5), notice.Start, name)
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := "`" + name + "`"
	if cs := f.posts(5); len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want one %q", cs, want)
	}
}

// removedDiscussStartKind is the notice kind of the discuss fallback
// comment that a follow-up's 💬 reaction replaced; outbox rows queued
// before the deploy may still carry it.
const removedDiscussStartKind = "discuss-start"

// TestQueuedDiscussStartFailsPermanently: a discuss-start notice queued
// before the deploy fails permanently and posts nothing.
func TestQueuedDiscussStartFailsPermanently(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	err := executor(f, nil).Execute(ctx, action.Notice(action.Task(5), removedDiscussStartKind, "9"))
	want := `permanent: no text for notice kind "discuss-start"`
	if !outcome.IsPermanent(err) || err.Error() != want {
		t.Fatalf("err %v, want permanent %q", err, want)
	}
	if len(f.posts(5)) != 0 {
		t.Fatalf("comments %+v, want none", f.posts(5))
	}
}

// TestLabelConditions: a removal takes the label off the task's row; an
// add puts on a label of any title, none needing to exist beforehand, as
// Gordon's service user made it.
func TestLabelConditions(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "in progress"}}})
	ex := executor(f, nil)
	removal := action.New(action.RemoveLabel, action.Task(5), "in progress")
	if err := ex.Execute(ctx, removal); err != nil || len(f.get(5).Labels) != 0 {
		t.Fatalf("removal: %v, labels %v", err, labels(f.get(5)))
	}
	added := action.New(action.AddLabel, action.Task(5), "brand-new")
	if err := ex.Execute(ctx, added); err != nil {
		t.Fatal(err)
	}
	if want := []store.TaskLabel{{Title: "brand-new", CreatedBy: gordon}}; !reflect.DeepEqual(f.g.get(5).labels, want) {
		t.Fatalf("labels %+v, want %+v", f.g.get(5).labels, want)
	}
}

// TestRetiredKindsHaveNoWriter: the kinds that only wrote a Vikunja card
// (a bucket move, a reaction on a task comment, a status projection) are
// no task writes any more: one is refused for good and never recovered,
// writing nothing (202612170825_retired_task_actions.sql finished those
// still queued).
func TestRetiredKindsHaveNoWriter(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	for _, a := range []action.Action{action.New("move-bucket", action.Task(5), "Doing"),
		action.New(action.React, action.TaskComment(9), "eyes"),
		action.New("project-status", action.Task(5), string(store.StatusRunning))} {
		if applied, err := ex.Recover(ctx, a); err != nil || applied {
			t.Fatalf("%s: Recover = %v, %v; want not applied", a.Key, applied, err)
		}
		err := ex.Execute(ctx, a)
		if want := "permanent: no task writer for " + string(a.Kind); !outcome.IsPermanent(err) || err.Error() != want {
			t.Fatalf("%s: Execute = %v, want %s", a.Key, err, want)
		}
	}
	if len(f.g.writes) != 0 || len(f.starts.queued) != 0 {
		t.Fatalf("writes %v, queued %v; want none", f.g.writes, f.starts.keys())
	}
}

// TestTaskKeyNamingNoTask: a write on a Gordon id naming no task fails
// for good, with the store's ErrNoTask, writing nothing.
func TestTaskKeyNamingNoTask(t *testing.T) {
	f := newFake(t)
	ex := executor(f, nil)
	assign := action.New(action.AssignIfUnassigned, action.Task(404), "claude-opus")
	assign.Detail = "3"
	sync := action.New(action.SyncLabel, action.Task(404), "auto-merge")
	sync.Detail = "404"
	for _, a := range []action.Action{action.New(action.AddLabel, action.Task(404), "chain"),
		action.New(action.RemoveLabel, action.Task(404), "chain"),
		action.New(action.Assign, action.Task(404), "claude-opus"), assign, sync,
		action.New(action.MarkDone, action.Task(404), "")} {
		err := ex.Execute(ctx, a)
		if !outcome.IsPermanent(err) || !errors.Is(err, store.ErrNoTask) ||
			err.Error() != "permanent: task 404: "+store.ErrNoTask.Error() {
			t.Errorf("%s: Execute = %v, want permanent ErrNoTask", a.Kind, err)
		}
		if applied, err := ex.Recover(ctx, a); !outcome.IsPermanent(err) || !errors.Is(err, store.ErrNoTask) || applied {
			t.Errorf("%s: Recover = %v, %v; want permanent ErrNoTask", a.Kind, applied, err)
		}
	}
	if len(f.g.writes) != 0 {
		t.Fatalf("writes %v, want none", f.g.writes)
	}
}

// TestAssign: an assign makes the user the agent of a task imported from
// Vikunja, on its row; a task with another agent keeps it.
func TestAssign(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.New(action.Assign, action.Task(5), "claude-opus")); err != nil ||
		f.g.get(5).row.Agent != "claude-opus" {
		t.Fatalf("assign: %v, agent %q", err, f.g.get(5).row.Agent)
	}
	if want := []string{"agent 5 claude-opus"}; !slices.Equal(f.g.writes, want) {
		t.Fatalf("writes %v, want %v", f.g.writes, want)
	}
	f.put(Task{ID: 6, ProjectID: 3, Assignees: []User{{Username: "gpt-sol"}}})
	before := len(f.g.writes)
	if err := ex.Execute(ctx, action.New(action.Assign, action.Task(6), "claude-opus")); err != nil ||
		len(f.g.writes) != before || f.g.get(6).row.Agent != "gpt-sol" {
		t.Fatalf("a task with its own agent was reassigned: %v, agent %q", err, f.g.get(6).row.Agent)
	}
}

func TestAssignIfUnassigned(t *testing.T) {
	f := newFake(t)
	ex := executor(f, nil)
	a := action.New(action.AssignIfUnassigned, action.Task(5), "claude-opus")
	a.Detail = "3"
	f.put(Task{ID: 5, ProjectID: 3})
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("recover unassigned task: applied %v, err %v", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || f.g.get(5).row.Agent != "claude-opus" {
		t.Fatalf("assign-if-unassigned: %v, agent %q", err, f.g.get(5).row.Agent)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("recover assigned task: applied %v, err %v", applied, err)
	}
	// The discuss label is inert: it no longer holds the assignment back.
	f.put(Task{ID: 7, ProjectID: 3, Labels: []Label{{Title: "discuss"}}})
	labelled := action.New(action.AssignIfUnassigned, action.Task(7), "claude-opus")
	labelled.Detail = "3"
	if err := ex.Execute(ctx, labelled); err != nil || f.g.get(7).row.Agent != "claude-opus" {
		t.Fatalf("assign-if-unassigned with the discuss label: %v, agent %q", err, f.g.get(7).row.Agent)
	}
	for _, tc := range []struct {
		name string
		task Task
	}{
		{name: "assigned to another user", task: Task{ID: 5, ProjectID: 3, Assignees: []User{{Username: "eric"}}}},
		{name: "moved to another project", task: Task{ID: 5, ProjectID: 4}},
		{name: "no-agent label", task: Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "no-agent"}}}},
		{name: "chain label", task: Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "chain"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.put(tc.task)
			before := len(f.g.writes)
			if err := ex.Execute(ctx, a); err != nil || len(f.g.writes) != before {
				t.Fatalf("execute: err %v, writes %d, want %d", err, len(f.g.writes), before)
			}
			if applied, err := ex.Recover(ctx, a); err != nil || !applied || len(f.g.writes) != before {
				t.Fatalf("recover: applied %v, err %v, writes %d, want %d", applied, err, len(f.g.writes), before)
			}
		})
	}
}

// TestSyncLabelKeepsProvenance: the subtask gets exactly the parent's
// auto-merge label made by the trusted creator, and loses a lookalike.
func TestSyncLabelKeepsProvenance(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 1, ProjectID: 3, Labels: []Label{{Title: "auto-merge", CreatedBy: User{Username: "eric"}}}})
	f.put(Task{ID: 2, ProjectID: 3, Labels: []Label{{Title: "auto-merge", CreatedBy: User{Username: "mallory"}}}})
	ex := executor(f, nil)
	a := action.New(action.SyncLabel, action.Task(2), "auto-merge")
	a.Detail = "1"
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, want := f.g.get(2).labels, []store.TaskLabel{{Title: "auto-merge", CreatedBy: "eric"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("subtask labels %+v, want only %+v", got, want)
	}
	f.put(Task{ID: 1, ProjectID: 3})
	if err := ex.Execute(ctx, a); err != nil || len(f.get(2).Labels) != 0 {
		t.Fatalf("parent without the label: %v, subtask %+v", err, f.get(2).Labels)
	}
}

func TestMarkDone(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Title: "Ship it", Labels: []Label{{Title: "in progress"}}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.New(action.MarkDone, action.Task(5), "")); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5); !got.Done || got.Title != "Ship it" || got.ProjectID != 3 ||
		!slices.Equal(labels(got), []string{"in progress"}) {
		t.Fatalf("after mark done: %+v, want the task kept with done set", got)
	}
}

// TestStopNoticeAndRetiredUnanswered renders the cancel stop notice: it
// names the deleted Tasks and says nothing of an in-progress label the
// task still carries. The retired unanswered notice has no text: one
// still queued is refused for good, posting nothing.
func TestStopNoticeAndRetiredUnanswered(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "in progress"}},
		Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.Task(5), notice.CancelStop, "a,b")); err != nil {
		t.Fatal(err)
	}
	err := ex.Execute(ctx, action.Notice(action.Task(5), "unanswered", "9:multiple-agent-assignees"))
	if !outcome.IsPermanent(err) || err.Error() != `permanent: no text for notice kind "unanswered"` {
		t.Fatalf("unanswered notice: %v, want permanent: no text for its kind", err)
	}
	cs := f.posts(5)
	if len(cs) != 1 || !strings.Contains(cs[0].Comment, "`a`, `b`") ||
		strings.Contains(cs[0].Comment, "LABEL COULD NOT BE REMOVED") {
		t.Fatalf("comments %+v, want the stop notice alone", cs)
	}
}

// TestCancelStopNotice pins a cancel command's stop notice: it says to
// send the start command for a new agent.
func TestCancelStopNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := executor(f, nil).Execute(ctx, action.Notice(action.Task(5), notice.CancelStop, "a,b")); err != nil {
		t.Fatal(err)
	}
	if want := notice.CancelText("/gordon", []string{"a", "b"}); len(f.posts(5)) != 1 || f.posts(5)[0].Comment != want {
		t.Errorf("comments %+v, want %q", f.posts(5), want)
	}
}

// TestPRRunsStopNotice pins a cancel's stop notice of the pull-request
// runs it stopped alone: it names each, and the re-review command.
func TestPRRunsStopNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := executor(f, nil).Execute(ctx, action.Notice(action.Task(5), notice.PRRunsStop, "a,b")); err != nil {
		t.Fatal(err)
	}
	want := "STOPPED. KELOS TASKS DELETED: `a`, `b`. THE PULL REQUEST STAYS OPEN AS IT IS, AND THE TASK WHERE IT WAS. " +
		"TO REVIEW ITS HEAD AGAIN: THE RE-REVIEW BUTTON ON THE TASK IN GORDON, OR A `/gordon re-review` COMMENT ON THE TASK; " +
		"A NEW PUSH IS REVIEWED ANYWAY. ANYTHING THE STOPPED RUNS PUSHED STAYS ON THE PULL REQUEST'S BRANCH."
	if len(f.posts(5)) != 1 || f.posts(5)[0].Comment != want {
		t.Errorf("comments %+v, want %q", f.posts(5), want)
	}
}

// TestRemovedNoticesRefused pins that the notices Gordon no longer posts
// (a drag's stop, Doing unassigned and the blocker wait of the Kanban
// buckets it no longer reads; a held run's queued notice), when one is
// still queued or an old pod queues one during a rollout, fail permanently
// and post nothing (202612212319_retired_queued_notice.sql finishes the
// held run's queued notices waiting at the deploy).
func TestRemovedNoticesRefused(t *testing.T) {
	for _, kind := range []string{notice.Stop, "doing-unassigned", "blocker-wait", "queued"} {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		err := executor(f, nil).Execute(ctx, action.Notice(action.Task(5), kind, "1"))
		if !outcome.IsPermanent(err) || !strings.Contains(err.Error(), `no text for notice kind "`+kind+`"`) ||
			len(f.posts(5)) != 0 {
			t.Errorf("%s: err %v, %d comments; want permanent, none", kind, err, len(f.posts(5)))
		}
	}
}

func TestStartNoticeOfUnknownRun(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	err := executor(f, runs{}).Execute(ctx, action.Notice(action.Task(5), notice.Start, "gone"))
	if !errors.Is(err, store.ErrUnknownRun) {
		t.Fatalf("unknown run: %v", err)
	}
}
