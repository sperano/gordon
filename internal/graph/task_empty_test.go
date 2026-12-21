package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestTaskWithNothingRecordedAnswersEmpty: a task with no runs, pull
// requests, run streams, cost or agent subtasks reads them empty, and
// shows in the inbox as any other.
func TestTaskWithNothingRecordedAnswersEmpty(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), view(3, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ task(id: 3) { id title runs { name } pullRequests { number }
		runStreams { runName } cost { status costUSD runs { taskUid } } agentSubtasks { proposals { id } } } }`),
		`{"task":{"id":"3","title":"Task C","runs":[],"pullRequests":[],"runStreams":[],
		"cost":{"status":"UNKNOWN","costUSD":null,"runs":[]},"agentSubtasks":{"proposals":[]}}}`)
	s.Views[1].Row.Status = store.StatusReview
	wantData(t, run(t, s, `{ inbox { review { id } } }`),
		`{"inbox":{"review":[{"id":"3"}]}}`)
}
