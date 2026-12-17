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
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

var ctx = context.Background()

const runName = "vikunja-hollingsworth-claude-opus-5"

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

// TestForgedMarkerDoesNotSuppress: the same marker in the owner's comment
// is no notice of Gordon's.
func TestForgedMarkerDoesNotSuppress(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, startRun())
	a := action.Notice(action.VikunjaTask(5), notice.Start, runName)
	f.seed(5, Comment{ID: 1, Author: User{Username: "eric"},
		Comment: notice.ActionMarker(a.Key) + "<!-- kelos:start task=" + runName + " -->"})
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.posts(5)) != 2 {
		t.Fatalf("Execute = %v, %d comments, want Gordon's notice posted", err, len(f.posts(5)))
	}
}

// TestLegacyNoticeCounts: the start notice the legacy init container
// posted for the same Task (as Gordon's user) is not posted again.
func TestLegacyNoticeCounts(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, startRun())
	f.seed(5, Comment{ID: 1, Author: User{Username: gordon}, Comment: "<p>x</p>" + "<!-- kelos:start task=" + runName + " -->"})
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Start, runName)); err != nil || len(f.posts(5)) != 1 {
		t.Fatalf("Execute = %v, %d comments, want none added", err, len(f.posts(5)))
	}
}

// TestDiscussFollowUpStartIsOneComment: a discuss follow-up's start
// notice is a new comment, carrying no marker, and it is posted once.
func TestDiscussFollowUpStartIsOneComment(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	name := "vikunja-fu-hollingsworth-5-c9"
	ex := executor(f, runs{name: {Name: name, Family: run.TaskFollowUpDiscuss,
		Identity: run.Identity{Family: run.TaskFollowUpDiscuss, TaskID: 5, CommentID: 9}}})
	a := action.Notice(action.VikunjaTask(5), notice.Start, name)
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
	err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(5), removedDiscussStartKind, "9"))
	want := `permanent: no text for notice kind "discuss-start"`
	if !worker.IsPermanent(err) || err.Error() != want {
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
	removal := action.New(action.RemoveLabel, action.VikunjaTask(5), "in progress")
	if err := ex.Execute(ctx, removal); err != nil || len(f.get(5).Labels) != 0 {
		t.Fatalf("removal: %v, labels %v", err, labels(f.get(5)))
	}
	added := action.New(action.AddLabel, action.VikunjaTask(5), "brand-new")
	if err := ex.Execute(ctx, added); err != nil {
		t.Fatal(err)
	}
	if want := []store.TaskLabel{{Title: "brand-new", CreatedBy: gordon}}; !reflect.DeepEqual(f.g.get(5).labels, want) {
		t.Fatalf("labels %+v, want %+v", f.g.get(5).labels, want)
	}
}

// TestRetiredKindsWriteNothing: a bucket move, a reaction and a status
// projection queued before Vikunja was retired are applied, whatever
// their target, and write nothing.
func TestRetiredKindsWriteNothing(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	for _, a := range []action.Action{action.New(action.MoveBucket, action.VikunjaTask(5), "Doing"),
		action.New(action.React, action.VikunjaComment(9), "eyes"),
		action.New(action.ProjectStatus, action.VikunjaTask(5), string(store.StatusRunning)),
		action.New(action.MoveBucket, action.VikunjaTask(404), "Doing")} {
		if applied, err := ex.Recover(ctx, a); err != nil || !applied {
			t.Fatalf("%s: Recover = %v, %v; want applied", a.Key, applied, err)
		}
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatalf("%s: Execute = %v", a.Key, err)
		}
	}
	if len(f.g.writes) != 0 || len(f.starts.queued) != 0 {
		t.Fatalf("writes %v, queued %v; want none", f.g.writes, f.starts.keys())
	}
}

// TestTaskKeyNamingNoTask: a write on a task key naming no task fails
// for good, with the store's ErrNoTask, writing nothing.
func TestTaskKeyNamingNoTask(t *testing.T) {
	f := newFake(t)
	ex := executor(f, nil)
	assign := action.New(action.AssignIfUnassigned, action.VikunjaTask(404), "claude-opus")
	assign.Detail = "3"
	sync := action.New(action.SyncLabel, action.VikunjaTask(404), "auto-merge")
	sync.Detail = "404"
	for _, a := range []action.Action{action.New(action.AddLabel, action.VikunjaTask(404), "chain"),
		action.New(action.RemoveLabel, action.VikunjaTask(404), "chain"),
		action.New(action.Assign, action.VikunjaTask(404), "claude-opus"), assign, sync,
		action.New(action.MarkDone, action.VikunjaTask(404), "")} {
		err := ex.Execute(ctx, a)
		if !worker.IsPermanent(err) || !errors.Is(err, store.ErrNoTask) ||
			err.Error() != "permanent: task key 404: "+store.ErrNoTask.Error() {
			t.Errorf("%s: Execute = %v, want permanent ErrNoTask", a.Kind, err)
		}
		if applied, err := ex.Recover(ctx, a); !worker.IsPermanent(err) || !errors.Is(err, store.ErrNoTask) || applied {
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
	if err := ex.Execute(ctx, action.New(action.Assign, action.VikunjaTask(5), "claude-opus")); err != nil ||
		f.g.get(5).row.Agent != "claude-opus" {
		t.Fatalf("assign: %v, agent %q", err, f.g.get(5).row.Agent)
	}
	if want := []string{"agent 5 claude-opus"}; !slices.Equal(f.g.writes, want) {
		t.Fatalf("writes %v, want %v", f.g.writes, want)
	}
	f.put(Task{ID: 6, ProjectID: 3, Assignees: []User{{Username: "gpt-sol"}}})
	before := len(f.g.writes)
	if err := ex.Execute(ctx, action.New(action.Assign, action.VikunjaTask(6), "claude-opus")); err != nil ||
		len(f.g.writes) != before || f.g.get(6).row.Agent != "gpt-sol" {
		t.Fatalf("a task with its own agent was reassigned: %v, agent %q", err, f.g.get(6).row.Agent)
	}
}

func TestAssignIfUnassigned(t *testing.T) {
	f := newFake(t)
	ex := executor(f, nil)
	a := action.New(action.AssignIfUnassigned, action.VikunjaTask(5), "claude-opus")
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
	for _, tc := range []struct {
		name string
		task Task
	}{
		{name: "assigned to another user", task: Task{ID: 5, ProjectID: 3, Assignees: []User{{Username: "eric"}}}},
		{name: "moved to another project", task: Task{ID: 5, ProjectID: 4}},
		{name: "no-agent label", task: Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "no-agent"}}}},
		{name: "chain label", task: Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "chain"}}}},
		{name: "discuss label", task: Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "discuss"}}}},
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
	a := action.New(action.SyncLabel, action.VikunjaTask(2), "auto-merge")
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
	if err := ex.Execute(ctx, action.New(action.MarkDone, action.VikunjaTask(5), "")); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5); !got.Done || got.Title != "Ship it" || got.ProjectID != 3 ||
		!slices.Equal(labels(got), []string{"in progress"}) {
		t.Fatalf("after mark done: %+v, want the task kept with done set", got)
	}
}

// TestUnansweredAndStop renders the notices: the unanswered one reads
// the task's agent now; the cancel stop notice names the deleted Tasks and
// says nothing of an in-progress label the task still carries.
func TestUnansweredAndStop(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Labels: []Label{{Title: "in progress"}},
		Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Unanswered, "9:multiple-agent-assignees")); err != nil {
		t.Fatal(err)
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.CancelStop, "a,b")); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(5)
	if len(cs) != 2 || !strings.Contains(cs[0].Comment, "(VIKUNJA COMMENT 9)") ||
		!strings.Contains(cs[0].Comment, "(`claude-opus`)") ||
		!strings.Contains(cs[1].Comment, "`a`, `b`") ||
		strings.Contains(cs[1].Comment, "LABEL COULD NOT BE REMOVED") {
		t.Fatalf("comments %+v", cs)
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Unanswered, "bad")); !worker.IsPermanent(err) {
		t.Fatalf("malformed detail: %v, want permanent", err)
	}
}

// TestCancelStopNotice pins a cancel command's stop notice: it says to
// send the start command for a new agent.
func TestCancelStopNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(5), notice.CancelStop, "a,b")); err != nil {
		t.Fatal(err)
	}
	if want := notice.CancelText("/gordon", []string{"a", "b"}); len(f.posts(5)) != 1 || f.posts(5)[0].Comment != want {
		t.Errorf("comments %+v, want %q", f.posts(5), want)
	}
}

// TestRemovedBucketNoticesRefused pins that the notices of the Kanban
// buckets Gordon no longer reads (a drag's stop, Doing unassigned, the
// blocker wait), queued before the deploy, fail permanently and post
// nothing.
func TestRemovedBucketNoticesRefused(t *testing.T) {
	for _, kind := range []string{notice.Stop, "doing-unassigned", "blocker-wait"} {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(5), kind, "1"))
		if !worker.IsPermanent(err) || !strings.Contains(err.Error(), `no text for notice kind "`+kind+`"`) ||
			len(f.posts(5)) != 0 {
			t.Errorf("%s: err %v, %d comments; want permanent, none", kind, err, len(f.posts(5)))
		}
	}
}

func TestStartNoticeOfUnknownRun(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	err := executor(f, runs{}).Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Start, "gone"))
	if !errors.Is(err, store.ErrUnknownRun) {
		t.Fatalf("unknown run: %v", err)
	}
}
