package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// gordonIDOf is the Gordon id of task id's row, failing the test when
// it has none.
func gordonIDOf(t *testing.T, dbURL string, id int64) int64 {
	t.Helper()
	var got int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE id = $1`, []any{id}, &got)
	return got
}

// TestRecordPullRequestOnAGordonBranch: a pull request on a
// kelos/task-<id> branch is recorded under the task its Gordon id names;
// one naming no task records nothing.
func TestRecordPullRequestOnAGordonBranch(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	pr := agentPR(t, dbURL, 11, 4, "a.go")
	pr.HeadRef = run.GordonRef(gordonIDOf(t, dbURL, 11)).Branch()
	if err := s.RecordPullRequest(ctx, pr, true); err != nil {
		t.Fatal(err)
	}
	unknown := agentPR(t, dbURL, 11, 5, "b.go")
	unknown.HeadRef = run.GordonRef(gordonIDOf(t, dbURL, 13) + 100).Branch()
	if err := s.RecordPullRequest(ctx, unknown, true); err != nil {
		t.Fatal(err)
	}
	var rows []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(vikunja_id || '#' || number ORDER BY number), '{}')
		FROM pull_request_files`, nil, &rows)
	if len(rows) != 1 || rows[0] != "11#4" {
		t.Fatalf("recorded %v, want only PR 4 under task 11", rows)
	}
}

// TestSiblingWakeNamesTheSiblingsBranch: the readiness delivery a closed
// pull request queues for an open sibling's carries the sibling's agent
// branch, kelos/task-<Gordon id>.
func TestSiblingWakeNamesTheSiblingsBranch(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	want := run.GordonRef(gordonIDOf(t, dbURL, 12)).Branch()
	closed := agentPR(t, dbURL, 11, 4)
	closed.State = "closed"
	for _, p := range []event.PullRequest{agentPR(t, dbURL, 12, 6, "a.go"), closed} {
		if err := s.RecordPullRequest(ctx, p, true); err != nil {
			t.Fatal(err)
		}
	}
	it := claimOne(t, s, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil || ev.GitHub.PullRequest.Number != 6 || ev.GitHub.PullRequest.HeadRef != want {
		t.Errorf("queued %+v, %v; want PR 6 on %s", ev.GitHub, err, want)
	}
}
