package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// gordonOnlyView is task 3, which has no Vikunja task.
func gordonOnlyView() store.TaskView {
	v := view(3, store.StatusBacklog, 0)
	v.Row.VikunjaID = store.NoVikunjaID
	return v
}

func withoutVikunjaStore() *graphtest.Store {
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), gordonOnlyView()}}
}

// TestTaskWithoutVikunjaAnswersNull: a task without a Vikunja task reads
// with a null vikunjaId, as a task and as a summary, and its runs, pull
// requests, run streams, cost and agent subtasks read empty.
func TestTaskWithoutVikunjaAnswersNull(t *testing.T) {
	s := withoutVikunjaStore()
	wantData(t, run(t, s, `{ task(id: 3) { id vikunjaId title runs { name } pullRequests { number }
		runStreams { runName } cost { status costUSD runs { taskUid } } agentSubtasks { proposals { id } } } }`),
		`{"task":{"id":"3","vikunjaId":null,"title":"Task C","runs":[],"pullRequests":[],"runStreams":[],
		"cost":{"status":"UNKNOWN","costUSD":null,"runs":[]},"agentSubtasks":{"proposals":[]}}}`)
	s.Views[1].Row.Status = store.StatusReview
	wantData(t, run(t, s, `{ inbox { review { id vikunjaId } } }`),
		`{"inbox":{"review":[{"id":"3","vikunjaId":null}]}}`)
}

// TestCommandWithoutVikunja: a command on a task without a Vikunja task,
// a relation to one and a new task's relation to one are stored naming
// it by its task key, its Gordon id; the outcome of a command on one
// reads as any other's.
func TestCommandWithoutVikunja(t *testing.T) {
	for name, c := range map[string]struct {
		q         string
		task, rel int64
	}{
		"start":       {`mutation { startTask(id: 3, key: "k") { task } }`, 3, 0},
		"relation to": {`mutation { setRelation(id: 1, key: "k", kind: RELATED, other: 3) { task } }`, 1001, 3},
	} {
		s := withoutVikunjaStore()
		if got := run(t, s, c.q).messages(); len(got) != 0 {
			t.Fatalf("%s: errors %q", name, got)
		}
		if len(s.Commands) != 1 || s.Commands[0].Task != c.task ||
			(c.rel != 0 && (s.Commands[0].Relation == nil || s.Commands[0].Relation.Other != c.rel)) {
			t.Errorf("%s: stored %+v, want task %d, other %d", name, s.Commands, c.task, c.rel)
		}
	}
	s := withoutVikunjaStore()
	q := `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {relations: [{kind: PARENT, other: 3}]}) { duplicate } }`
	if got := run(t, s, q).messages(); len(got) != 0 {
		t.Fatalf("new relation: errors %q", got)
	}
	if len(s.Commands) != 1 || len(s.Commands[0].NewTask.Relations) != 1 || s.Commands[0].NewTask.Relations[0].Other != 3 {
		t.Errorf("new relation: stored %+v, want a relation to task key 3", s.Commands)
	}
	wantData(t, run(t, s, `{ commandOutcome(id: 3, key: "k") { state } }`), `{"commandOutcome":{"state":"WAITING"}}`)
}

// TestParseQuickAddRelatesATaskWithoutVikunja: a relation to a task
// without a Vikunja task is a chip like any other.
func TestParseQuickAddRelatesATaskWithoutVikunja(t *testing.T) {
	s := settingsStore()
	s.Views = []store.TaskView{view(1, store.StatusBacklog, 0), gordonOnlyView()}
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T #3", project: "gordon") { ok relations { task }
		chips { kind value detail error } } }`),
		`{"parseQuickAdd":{"ok":true,"relations":[{"task":"3"}],"chips":[{"kind":"RELATION","value":"related:3",
		"detail":"Task C","error":null}]}}`)
}

// TestTaskWithoutVikunjaReadsItsRunsByGordonID: the runs and pull
// requests of a task without a Vikunja task are the ones keyed by its
// task key, its Gordon id.
func TestTaskWithoutVikunjaReadsItsRunsByGordonID(t *testing.T) {
	s := withoutVikunjaStore()
	s.Runs = map[int64][]store.RunView{3: {{Name: "grdn-3-gordon-impl-opus", Family: "task-implement"}}}
	s.PRs = []store.PRLink{{Repository: "sperano/gordon", Number: 9, TaskID: 3}}
	wantData(t, run(t, s, `{ task(id: 3) { runs { name } pullRequests { number } } }`),
		`{"task":{"runs":[{"name":"grdn-3-gordon-impl-opus"}],"pullRequests":[{"number":9}]}}`)
}
