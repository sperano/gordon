package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestCompleteParentsListsOpenParentsOfClosedSubtasks pins the sweep's
// window: an open parent whose every subtask is done or won't do is
// listed; one with a subtask open, one closed, archived or deleted, the
// global chat task, a project's chat task, and a task with no subtask are
// not; after skips the keys up to it.
func TestCompleteParentsListsOpenParentsOfClosedSubtasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	open, done, wontDo := store.StatusWaitingOnYou, store.StatusDone, store.StatusWontDo
	rows := []store.TaskRow{
		taskRow(201, open), taskRow(202, done), taskRow(203, wontDo), // complete
		taskRow(210, open), taskRow(211, open), // a subtask open
		taskRow(220, done), taskRow(221, done), // closed parent
		taskRow(230, open), taskRow(231, done), // archived
		taskRow(240, open), taskRow(241, done), // deleted
		taskRow(251, done),                                   // the global chat task's subtask
		taskRow(252, done),                                   // a project chat task's subtask
		taskRow(260, open),                                   // no subtask
		taskRow(270, store.StatusReview), taskRow(271, done), // complete, in review
	}
	var rels []store.TaskRelation
	for _, p := range [][2]int64{{202, 201}, {203, 201}, {211, 210}, {221, 220}, {231, 230}, {241, 240}, {271, 270}} {
		rels = append(rels, store.TaskRelation{Task: p[0], Kind: store.RelationParent, Other: p[1]})
	}
	if _, err := s.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, r.ID, string(r.Status))
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = 230`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = 240`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'waiting_on_you' WHERE origin = 'global-chat'`)
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id)
		SELECT c.id, 'parent', g.id FROM tasks c, tasks g WHERE c.id = 251 AND g.origin = 'global-chat'`)
	projectChat, err := s.ProjectChatTask(ctx, "gordon")
	if err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'waiting_on_you' WHERE id = $1`, projectChat)
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES (252, 'parent', $1)`, projectChat)
	for _, origin := range []string{"global-chat", "project-chat"} {
		var chatSubtasks int
		storetest.QueryRow(t, dbURL, `SELECT count(*) FROM task_relations r JOIN tasks g ON g.id = r.other_id
			WHERE g.origin = $1 AND g.status = 'waiting_on_you'`, []any{origin}, &chatSubtasks)
		if chatSubtasks != 1 {
			t.Fatalf("the %s task has %d subtasks, want 1", origin, chatSubtasks)
		}
	}
	got, err := s.CompleteParents(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.CompleteParent{{Task: 201, Project: "gordon"}, {Task: 270, Project: "gordon"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("complete parents %+v, want %+v", got, want)
	}
	if got, err = s.CompleteParents(ctx, 0, 1); err != nil || !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("first page %+v (%v), want %+v", got, err, want[:1])
	}
	if got, err = s.CompleteParents(ctx, 201, 10); err != nil || !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("after 201 %+v (%v), want %+v", got, err, want[1:])
	}
}
