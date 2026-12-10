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

// TestCommandWithoutVikunjaIsRefused: a command on a task without a
// Vikunja task, a relation to one and the outcome of a command on one
// are refused, and nothing is stored: the router reads every task it
// decides from Vikunja.
func TestCommandWithoutVikunjaIsRefused(t *testing.T) {
	const refused = "the task has no Vikunja task: commands on it are not supported yet"
	for name, q := range map[string]string{
		"start":        `mutation { startTask(id: 3, key: "k") { task } }`,
		"relation to":  `mutation { setRelation(id: 1, key: "k", kind: RELATED, other: 3) { task } }`,
		"new relation": `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {relations: [{kind: PARENT, other: 3}]}) { duplicate } }`,
		"outcome":      `{ commandOutcome(id: 3, key: "k") { state } }`,
	} {
		s := withoutVikunjaStore()
		a := run(t, s, q)
		if got := a.messages(); len(got) != 1 || got[0] != refused {
			t.Errorf("%s: errors %q, want [%q]", name, got, refused)
		}
		if len(s.Commands) != 0 {
			t.Errorf("%s: stored %+v, want nothing", name, s.Commands)
		}
	}
}

// TestParseQuickAddRefusesARelationWithoutVikunja: a relation to a task
// without a Vikunja task is the chip's error, as createTask refuses it.
func TestParseQuickAddRefusesARelationWithoutVikunja(t *testing.T) {
	s := settingsStore()
	s.Views = []store.TaskView{view(1, store.StatusBacklog, 0), gordonOnlyView()}
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T #3", project: "gordon") { ok relations { task }
		chips { kind value detail error } } }`),
		`{"parseQuickAdd":{"ok":false,"relations":[],"chips":[{"kind":"RELATION","value":null,"detail":null,
		"error":"the task has no Vikunja task: commands on it are not supported yet"}]}}`)
}
