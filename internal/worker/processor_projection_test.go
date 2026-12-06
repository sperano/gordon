package worker

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
)

// TestDecisionQueuesTheProjection: a task whose card does not show its
// status gets a project-status action, counted and logged under the
// projection family, beside the family the delivery routed.
func TestDecisionQueuesTheProjection(t *testing.T) {
	e := newEnv(t)
	id := e.accept(t, storedDelivery(t, event.SourceVikunja, nil, implementBody))
	idle := eligible()
	idle.Buckets = []string{"To-Do"}
	idle.Labels = append(idle.Labels, "gordon:running")
	e.tasks.tasks[implementTaskID] = idle
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'project-status'
		AND key = 'project-status:vikunja/task/4101:backlog' AND family = 'vikunja-projection'`, id); n != 1 {
		t.Fatalf("%d backlog projections queued, want 1", n)
	}
	if v := testutil.ToFloat64(e.metric.Decisions.WithLabelValues("vikunja", "vikunja-projection", "act", "true")); v != 1 {
		t.Fatalf("projection decisions counted %v, want 1", v)
	}
	want := `"vikunja-projection":{"outcome":"act","executed":true,"actions":1}`
	if !strings.Contains(e.logs.String(), want) {
		t.Fatalf("decision log lacks %s: %s", want, e.logs.String())
	}
}
