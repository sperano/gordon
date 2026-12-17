package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// gordonOnlyView is task 3, created in Gordon (no imported task key).
func gordonOnlyView() store.TaskView {
	v := view(3, store.StatusBacklog, 0)
	v.Row.Key = 0
	return v
}

func gordonCreatedStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), gordonOnlyView()}}
}

// TestGordonCreatedTaskAnswersEmpty: a task created in Gordon reads
// as a task and as a summary, and its runs, pull
// requests, run streams, cost and agent subtasks read empty.
func TestGordonCreatedTaskAnswersEmpty(t *testing.T) {
	s := gordonCreatedStore()
	wantData(t, run(t, s, `{ task(id: 3) { id title runs { name } pullRequests { number }
		runStreams { runName } cost { status costUSD runs { taskUid } } agentSubtasks { proposals { id } } } }`),
		`{"task":{"id":"3","title":"Task C","runs":[],"pullRequests":[],"runStreams":[],
		"cost":{"status":"UNKNOWN","costUSD":null,"runs":[]},"agentSubtasks":{"proposals":[]}}}`)
	s.Views[1].Row.Status = store.StatusReview
	wantData(t, run(t, s, `{ inbox { review { id } } }`),
		`{"inbox":{"review":[{"id":"3"}]}}`)
}

// TestCommandOnAGordonCreatedTask: a command on a task created in Gordon,
// a relation to one and a new task's relation to one are stored naming
// it by its task key, its Gordon id; the outcome of a command on one
// reads as any other's.
func TestCommandOnAGordonCreatedTask(t *testing.T) {
	for name, c := range map[string]struct {
		q         string
		task, rel int64
	}{
		"start":       {`mutation { startTask(id: 3, key: "k") { task } }`, 3, 0},
		"relation to": {`mutation { setRelation(id: 1, key: "k", kind: RELATED, other: 3) { task } }`, 1001, 3},
	} {
		s := gordonCreatedStore()
		if got := run(t, s, c.q).messages(); len(got) != 0 {
			t.Fatalf("%s: errors %q", name, got)
		}
		if len(s.Commands) != 1 || s.Commands[0].Task != c.task ||
			(c.rel != 0 && (s.Commands[0].Relation == nil || s.Commands[0].Relation.Other != c.rel)) {
			t.Errorf("%s: stored %+v, want task %d, other %d", name, s.Commands, c.task, c.rel)
		}
	}
	s := gordonCreatedStore()
	q := `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {relations: [{kind: PARENT, other: 3}]}) { duplicate } }`
	if got := run(t, s, q).messages(); len(got) != 0 {
		t.Fatalf("new relation: errors %q", got)
	}
	if len(s.Commands) != 1 || len(s.Commands[0].NewTask.Relations) != 1 || s.Commands[0].NewTask.Relations[0].Other != 3 {
		t.Errorf("new relation: stored %+v, want a relation to task key 3", s.Commands)
	}
	wantData(t, run(t, s, `{ commandOutcome(id: 3, key: "k") { state } }`), `{"commandOutcome":{"state":"WAITING"}}`)
}

// TestParseQuickAddRelatesAGordonCreatedTask: a relation to a task
// created in Gordon is a chip like any other.
func TestParseQuickAddRelatesAGordonCreatedTask(t *testing.T) {
	s := settingsStore()
	s.Views = []store.TaskView{view(1, store.StatusBacklog, 0), gordonOnlyView()}
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T #3", project: "gordon") { ok relations { task }
		chips { kind value detail error } } }`),
		`{"parseQuickAdd":{"ok":true,"relations":[{"task":"3"}],"chips":[{"kind":"RELATION","value":"related:3",
		"detail":"Task C","error":null}]}}`)
}

// TestGordonCreatedTaskReadsItsRunsByGordonID: the runs and pull
// requests of a task created in Gordon are the ones keyed by its
// task key, its Gordon id.
func TestGordonCreatedTaskReadsItsRunsByGordonID(t *testing.T) {
	s := gordonCreatedStore()
	s.Runs = map[int64][]store.RunView{3: {{Name: "grdn-3-gordon-impl-opus", Family: "task-implement"}}}
	s.PRs = []store.PRLink{{Repository: "sperano/gordon", Number: 9, TaskID: 3}}
	wantData(t, run(t, s, `{ task(id: 3) { runs { name } pullRequests { number } } }`),
		`{"task":{"runs":[{"name":"grdn-3-gordon-impl-opus"}],"pullRequests":[{"number":9}]}}`)
}
