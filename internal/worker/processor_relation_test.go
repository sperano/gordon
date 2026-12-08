package worker

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// webRelation is the web app's set-relation of the implement task.
func webRelation(key string, kind event.RelationKind, other int64) event.Command {
	return event.Command{Key: event.WebKeyPrefix + key, Task: implementTaskID, Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: kind, Other: other}}
}

// TestSetRelationCycleIsRefusedInTheThread: a blocker that already
// waits for the task through another one, in Gordon's stored relations,
// is refused with its reason in the thread and writes nothing; a blocker
// with no path back is set.
func TestSetRelationCycleIsRefusedInTheThread(t *testing.T) {
	e := newEnv(t)
	e.proc.State.Relations = e.store
	e.tasks.tasks[implementTaskID] = eligible()
	row := func(id int64) store.TaskRow {
		return store.TaskRow{VikunjaID: id, Project: "hollingsworth", Title: "T", Status: store.StatusBacklog, Mode: store.ModeDo}
	}
	if _, err := e.store.SyncTasks(ctx, []store.TaskRow{row(implementTaskID), row(7), row(8), row(9)}, []store.TaskRelation{
		{Task: 7, Kind: store.RelationBlockedBy, Other: 8}, {Task: 8, Kind: store.RelationBlockedBy, Other: implementTaskID},
	}); err != nil {
		t.Fatal(err)
	}
	id, _ := e.acceptWeb(t, webRelation("r1", event.RelationBlockedBy, 7))
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("command row %s (%s), want done", state, lastErr)
	}
	want := [][4]string{{"4101", "command", "", "set-relation blocked_by 7"}, {"4101", "notice", "gordon", "refused relation-cycle"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM actions`); n != 0 {
		t.Fatalf("%d actions, want none", n)
	}
	free, _ := e.acceptWeb(t, webRelation("r2", event.RelationBlockedBy, 9))
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'set-relation' AND value = 'blocked:9'`, free); n != 1 {
		t.Fatalf("%d set-relation actions for the free blocker, want 1", n)
	}
}

// TestBranchThroughTheProcessor: a create-task branched from a message
// is decided into its action and leaves its command, naming the
// message's entry, in its parent's thread.
func TestBranchThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.proc.State.Defaults = e.store
	id, _ := e.acceptWeb(t, event.Command{Key: event.WebKeyPrefix + "b1", Name: event.CommandCreateTask,
		Project: "hollingsworth", NewTask: &event.CommandNewTask{Title: "Cover the cap", BranchedFrom: 31,
			Relations: []event.CommandRelation{{Kind: event.RelationParent, Other: implementTaskID}}}})
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("command row %s (%s), want done", state, lastErr)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'create-task'
		AND detail::jsonb ->> 'branch' = '4101'`, id); n != 1 {
		t.Fatalf("%d create-task actions naming the branch's parent, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE vikunja_id = 4101 AND kind = 'command'
		AND detail = 'create-task' AND ref = 'entry/31' AND body = 'Cover the cap'
		AND key = 'command/project/hollingsworth/web-b1'`); n != 1 {
		t.Fatalf("%d branch entries in the parent's thread, want 1", n)
	}
}
