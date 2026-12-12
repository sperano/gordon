package graph_test

import (
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestRunEnd: a run's end answers every recorded field, its duration
// from the Task's creation to its completion; a run not seen finish has
// none, and an end missing its times or its stream's attempt answers
// null for each.
func TestRunEnd(t *testing.T) {
	started := created.Add(-90 * time.Second)
	exit := 1
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		Runs: map[int64][]store.RunView{1001: {
			{Name: "grdn-1-review", Family: "pr-review", State: "finished", Phase: "Succeeded", Generation: 1,
				CreatedAt: created, UpdatedAt: created, End: &store.RunEnd{Phase: "Succeeded", Message: "done",
					Response: "verified 0 of 4 batches", Started: &started, Completed: &created, HeadSHA: "abc123",
					ExitCode: &exit, Reason: "Error"}},
			{Name: "grdn-1-bare", Family: "pr-review", State: "finished", Phase: "Failed", Generation: 1,
				CreatedAt: started, UpdatedAt: created, End: &store.RunEnd{Phase: "Failed", Completed: &created}},
			{Name: "grdn-1-live", Family: "pr-review", State: "active", Generation: 1, CreatedAt: started,
				UpdatedAt: created}}}}
	a := run(t, s, `{ task(id: 1) { runs { name end { phase message response startedAt completedAt
		durationSeconds headSha exitCode reason } } } }`)
	wantData(t, a, `{"task":{"runs":[
		{"name":"grdn-1-review","end":{"phase":"Succeeded","message":"done","response":"verified 0 of 4 batches",
		"startedAt":"2026-12-01T09:58:30Z","completedAt":"2026-12-01T10:00:00Z","durationSeconds":90,
		"headSha":"abc123","exitCode":1,"reason":"Error"}},
		{"name":"grdn-1-bare","end":{"phase":"Failed","message":null,"response":null,"startedAt":null,
		"completedAt":"2026-12-01T10:00:00Z","durationSeconds":null,"headSha":null,"exitCode":null,"reason":null}},
		{"name":"grdn-1-live","end":null}]}}`)
}
