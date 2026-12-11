package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestTaskSaysItIsDeleted: a deleted task's page still answers, and says
// it is deleted; the board's and the inbox's summaries say it of the
// others too.
func TestTaskSaysItIsDeleted(t *testing.T) {
	deleted := view(1, store.StatusWontDo, 0)
	deleted.Deleted = true
	s := &graphtest.Store{Views: []store.TaskView{deleted, view(2, store.StatusRunning, 0)}}
	wantData(t, run(t, s, `{ task(id: 1) { id status deleted } }`),
		`{"task":{"id":"1","status":"WONT_DO","deleted":true}}`)
	wantData(t, run(t, s, `{ task(id: 2) { deleted } }`), `{"task":{"deleted":false}}`)
	wantData(t, run(t, s, `{ board(project: "gordon") { columns { tasks { id deleted } } } }`),
		`{"board":{"columns":[{"tasks":[]},{"tasks":[]},{"tasks":[{"id":"2","deleted":false}]},{"tasks":[]},
		{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]}]}}`)
}
