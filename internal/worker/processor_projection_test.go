package worker

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestDecisionChangesTheStatusWithoutProjecting: a decision that starts
// a run moves its task row's status, Gordon's own, and queues no
// project-status action: nothing writes the status back to Vikunja.
func TestDecisionChangesTheStatusWithoutProjecting(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'hollingsworth', 'T', 'backlog', 'do')`, implementTaskID)
	id := e.accept(t, storedDelivery(t, event.SourceVikunja, nil, implementBody))
	e.tasks.tasks[implementTaskID] = eligible()
	e.tick(t)
	if d := recorded(t, e, id); d.Outcome != route.Dispatch {
		t.Fatalf("decision %s/%s, want dispatch", d.Outcome, d.Reason)
	}
	if n := e.count(t, `SELECT count(*) FROM tasks WHERE vikunja_id = $1 AND status = 'running'`, implementTaskID); n != 1 {
		var status string
		storetest.QueryRow(t, e.dbURL, `SELECT status FROM tasks WHERE vikunja_id = $1`, []any{implementTaskID}, &status)
		t.Fatalf("task row status %s, want running", status)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE kind = 'project-status'`); n != 0 {
		t.Fatalf("%d project-status actions queued, want none", n)
	}
}
