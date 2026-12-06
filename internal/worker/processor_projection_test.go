package worker

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestDecisionQueuesTheProjection: a task whose card does not show its
// row's status gets a project-status action of the row's status (not one
// read from its labels or buckets), counted and logged under the
// projection family, beside the family the delivery routed.
func TestDecisionQueuesTheProjection(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, 'hollingsworth', 'T', 'waiting_on_you', 'do')`, implementTaskID)
	id := e.accept(t, storedDelivery(t, event.SourceVikunja, nil, implementBody))
	idle := eligible()
	idle.Buckets = []string{"To-Do"}
	idle.Labels = append(idle.Labels, "gordon:running")
	e.tasks.tasks[implementTaskID] = idle
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'project-status'
		AND key = 'project-status:vikunja/task/4101:waiting_on_you' AND family = 'vikunja-projection'
		AND project = 'hollingsworth'`, id); n != 1 {
		t.Fatalf("%d waiting_on_you projections queued, want 1", n)
	}
	if v := testutil.ToFloat64(e.metric.Decisions.WithLabelValues("vikunja", "vikunja-projection", "act", "true")); v != 1 {
		t.Fatalf("projection decisions counted %v, want 1", v)
	}
	want := `"vikunja-projection":{"outcome":"act","executed":true,"actions":1}`
	if !strings.Contains(e.logs.String(), want) {
		t.Fatalf("decision log lacks %s: %s", want, e.logs.String())
	}
}
