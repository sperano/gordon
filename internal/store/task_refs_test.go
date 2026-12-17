package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// gordonIDOf is the Gordon id of Vikunja task vikunjaID's row.
func gordonIDOf(t *testing.T, dbURL string, vikunjaID int64) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE task_key = $1`, []any{vikunjaID}, &id)
	return id
}

// TestResolveTask: a ref resolves to its row's ledger key: an imported
// task's Vikunja id, a task Gordon created its own Gordon id; 0 for no
// row.
func TestResolveTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, 11, "running", 0)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode) VALUES ($1, 'T', 'backlog', 'do')`, schedProject)
	var gordonOnly int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE task_key = id`, nil, &gordonOnly)
	cases := []struct {
		name string
		ref  run.TaskRef
		want int64
	}{
		{"Gordon ref", run.GordonRef(gordonIDOf(t, dbURL, 11)), 11},
		{"no row", run.GordonRef(gordonOnly + 100), 0},
		{"no Vikunja task: its Gordon id is its key", run.GordonRef(gordonOnly), gordonOnly},
	}
	for _, c := range cases {
		if got, err := s.ResolveTask(ctx, c.ref); err != nil || got != c.want {
			t.Errorf("%s: ResolveTask(%+v) = %d, %v; want %d", c.name, c.ref, got, err, c.want)
		}
	}
}

// TestLedgerRunTask: a task's runs are named and branched by its row's
// Gordon id, whatever runs it had before (named by its Vikunja id, or
// keeping its kelos/vikunja-<id> branch), and existing rows are left as
// they were.
func TestLedgerRunTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	for _, id := range []int64{11, 12, 13, 14} {
		seedSchedTask(t, dbURL, id, "running", 0)
	}
	inbox := seedInboxRow(t, dbURL, "seed/runs")
	for _, r := range []struct {
		name     string
		identity string
	}{
		{"vik-13-vigie-impl-opus", `{"task_id": 13}`},
		{"grdn-98-vigie-impl-opus", `{"task_id": 14, "gordon_task_id": 98, "gordon_lead": true, "vikunja_branch": true}`},
	} {
		storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
			VALUES ($1, 'task-implement', $1, $2, $3::jsonb, '{}', 'finished')`, r.name, inbox, r.identity)
	}
	led := s.Ledger(ctx)
	for _, task := range []int64{11, 12, 13, 14} {
		want := gordonIDOf(t, dbURL, task)
		if got := led.RunTask(task, route.TaskSeed{Project: "other", Title: "X", Mode: profile.ModeDiscuss}); got != want ||
			got == task || led.Err != nil {
			t.Errorf("RunTask(%d) = %d (%v), want its row's Gordon id %d", task, got, led.Err, want)
		}
	}
	var titles []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(DISTINCT project || '/' || title || '/' || mode) FROM tasks
		WHERE `+notGlobalChat, nil, &titles)
	if len(titles) != 1 || titles[0] != schedProject+"/T/do" {
		t.Errorf("rows %v, want every existing row as it was", titles)
	}
}

// TestLedgerRunTaskSeedsTheRow: a task without a row gets one from the
// seed, in the backlog, before its runs are keyed by its Gordon id; a
// ledger that already failed writes nothing.
func TestLedgerRunTaskSeedsTheRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	failed := s.Ledger(ctx)
	failed.Err = errors.New("earlier read failed")
	seed := route.TaskSeed{Project: schedProject, Title: "New", Mode: profile.ModeDiscuss}
	if got := failed.RunTask(99, seed); got != 0 {
		t.Errorf("RunTask on a failed ledger = %d, want none", got)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE `+notGlobalChat); n != 0 {
		t.Fatalf("a failed ledger wrote %d rows", n)
	}
	led := s.Ledger(ctx)
	got := led.RunTask(99, seed)
	if led.Err != nil || got != gordonIDOf(t, dbURL, 99) || got == 0 {
		t.Fatalf("RunTask(99) = %d (%v), want the new row's Gordon id", got, led.Err)
	}
	var row string
	storetest.QueryRow(t, dbURL, `SELECT project || '/' || title || '/' || status || '/' || mode FROM tasks WHERE task_key = 99`,
		nil, &row)
	if want := schedProject + "/New/backlog/discuss"; row != want {
		t.Errorf("row %q, want %q", row, want)
	}
}

// TestRecordPullRequestOnAGordonBranch: a pull request on a
// kelos/task-<id> branch is recorded under the ledger key of the task its
// Gordon id names; one naming no task records nothing.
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

// TestLedgerRunTaskSpendsNoIDOnAnExistingRow: keying the runs of a task
// that has a row draws no Gordon id, so the next task seeded takes the
// id right after its row's.
func TestLedgerRunTaskSpendsNoIDOnAnExistingRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seed := route.TaskSeed{Project: schedProject, Title: "New", Mode: profile.ModeDiscuss}
	led := s.Ledger(ctx)
	for range resyncPasses + 1 {
		led.RunTask(5, seed)
	}
	got := led.RunTask(6, seed)
	if want := gordonIDOf(t, dbURL, 5) + 1; led.Err != nil || got != want {
		t.Fatalf("RunTask(6) = %d (%v), want Gordon id %d", got, led.Err, want)
	}
}
