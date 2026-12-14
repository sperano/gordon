package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// preRunNamesV2Version is 0028_gordon_attachments.sql, the v2 migration
// right before 0029_vikunja_run_names.sql.
const preRunNamesV2Version = 28

// gordonIDOf is the Gordon id of Vikunja task vikunjaID's row.
func gordonIDOf(t *testing.T, dbURL string, vikunjaID int64) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE vikunja_id = $1`, []any{vikunjaID}, &id)
	return id
}

// TestResolveTask: a Vikunja ref is its own id, unread; a Gordon ref
// resolves to its row's Vikunja id, 0 for no row or a row without one.
func TestResolveTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, 11, "running", 0)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode) VALUES ($1, 'T', 'backlog', 'do')`, schedProject)
	var gordonOnly int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE vikunja_id IS NULL`, nil, &gordonOnly)
	cases := []struct {
		name string
		ref  run.TaskRef
		want int64
	}{
		{"Vikunja ref", run.VikunjaRef(77), 77},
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

// TestLedgerRunTask: a task's runs are keyed by its row's Gordon id;
// they keep its kelos/vikunja-<id> branch when its row is marked
// vikunja_run_names, one of its runs was named by its Vikunja id, or one
// led by its Gordon id kept that branch; a run named task-<id> keeps
// none.
func TestLedgerRunTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	for _, id := range []int64{11, 12, 13, 14, 15} {
		seedSchedTask(t, dbURL, id, "running", 0)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET vikunja_run_names = true WHERE vikunja_id = 12`)
	inbox := seedInboxRow(t, dbURL, "seed/runs")
	for _, r := range []struct {
		name     string
		task     int64
		identity string
	}{
		{"vik-13-vigie-impl-opus", 13, `{"task_id": 13}`},
		{"task-99-vigie-impl-opus", 14, `{"task_id": 14, "gordon_task_id": 99}`},
		{"grdn-98-vigie-impl-opus", 15, `{"task_id": 15, "gordon_task_id": 98, "gordon_lead": true, "vikunja_branch": true}`},
	} {
		storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
			VALUES ($1, 'task-implement', $1, $2, $3::jsonb, '{}', 'finished')`, r.name, inbox, r.identity)
	}
	led := s.Ledger(ctx)
	cases := map[int64]run.TaskKey{
		11: {GordonID: gordonIDOf(t, dbURL, 11)},
		12: {GordonID: gordonIDOf(t, dbURL, 12), VikunjaBranch: true},
		13: {GordonID: gordonIDOf(t, dbURL, 13), VikunjaBranch: true},
		14: {GordonID: gordonIDOf(t, dbURL, 14)},
		15: {GordonID: gordonIDOf(t, dbURL, 15), VikunjaBranch: true},
	}
	for task, want := range cases {
		if got := led.RunTask(task, route.TaskSeed{Project: "other", Title: "X", Mode: profile.ModeDiscuss}); got != want || led.Err != nil {
			t.Errorf("RunTask(%d) = %+v (%v), want %+v", task, got, led.Err, want)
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
	if got := failed.RunTask(99, seed); got != (run.TaskKey{}) {
		t.Errorf("RunTask on a failed ledger = %+v, want the zero key", got)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE `+notGlobalChat); n != 0 {
		t.Fatalf("a failed ledger wrote %d rows", n)
	}
	led := s.Ledger(ctx)
	got := led.RunTask(99, seed)
	if led.Err != nil || got != (run.TaskKey{GordonID: gordonIDOf(t, dbURL, 99)}) || got.GordonID == 0 {
		t.Fatalf("RunTask(99) = %+v (%v), want the new row's Gordon id", got, led.Err)
	}
	var row string
	storetest.QueryRow(t, dbURL, `SELECT project || '/' || title || '/' || status || '/' || mode FROM tasks WHERE vikunja_id = 99`,
		nil, &row)
	if want := schedProject + "/New/backlog/discuss"; row != want {
		t.Errorf("row %q, want %q", row, want)
	}
}

// TestRecordPullRequestOnAGordonBranch: a pull request on a
// kelos/task-<id> branch is recorded under the Vikunja task its Gordon id
// names; one naming no task with a Vikunja id records nothing.
func TestRecordPullRequestOnAGordonBranch(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	pr := agentPR(11, 4, "a.go")
	pr.HeadRef = run.GordonRef(gordonIDOf(t, dbURL, 11)).Branch()
	if err := s.RecordPullRequest(ctx, pr, true); err != nil {
		t.Fatal(err)
	}
	unknown := agentPR(11, 5, "b.go")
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
// branch: kelos/task-<Gordon id> for a task whose runs are keyed by it,
// kelos/vikunja-<id> for one marked vikunja_run_names.
func TestSiblingWakeNamesTheSiblingsBranch(t *testing.T) {
	for _, marked := range []bool{false, true} {
		s, dbURL := storetest.Open(t)
		seedSiblings(t, dbURL)
		storetest.Exec(t, dbURL, `UPDATE tasks SET vikunja_run_names = $1 WHERE vikunja_id = 12`, marked)
		want := run.GordonRef(gordonIDOf(t, dbURL, 12)).Branch()
		if marked {
			want = run.VikunjaRef(12).Branch()
		}
		closed := agentPR(11, 4)
		closed.State = "closed"
		for _, p := range []event.PullRequest{agentPR(12, 6, "a.go"), closed} {
			if err := s.RecordPullRequest(ctx, p, true); err != nil {
				t.Fatal(err)
			}
		}
		it := claimOne(t, s, "w")
		ev, err := event.Parse(it.Delivery())
		if err != nil || ev.GitHub.PullRequest.Number != 6 || ev.GitHub.PullRequest.HeadRef != want {
			t.Errorf("marked %v: queued %+v, %v; want PR 6 on %s", marked, ev.GitHub, err, want)
		}
	}
}

// TestVikunjaRunNamesMigration: 0029 marks every task row that exists,
// so their runs keep their Vikunja id; a row inserted after is unmarked.
func TestVikunjaRunNamesMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, preRunNamesV2Version); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode) VALUES (11, 'p', 'T', 'running', 'do')`)
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-preRunNamesV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after %04d", n, err, latest.V2-preRunNamesV2Version,
			preRunNamesV2Version)
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode) VALUES (12, 'p', 'T', 'running', 'do')`)
	var marked []int64
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(vikunja_id ORDER BY vikunja_id), '{}') FROM tasks
		WHERE vikunja_run_names`, nil, &marked)
	if len(marked) != 1 || marked[0] != 11 {
		t.Fatalf("marked %v, want only the row that existed before the migration", marked)
	}
}

// TestLedgerTaskRunsReadLegacyFamilies: a task's runs stored under a
// family's legacy vikunja-* name answer for the family, read under its
// current name, beside the ones stored under it.
func TestLedgerTaskRunsReadLegacyFamilies(t *testing.T) {
	s, dbURL := storetest.Open(t)
	inbox := seedInboxRow(t, dbURL, "seed/runs")
	for name, family := range map[string]string{"old": "vikunja-followup", "new": "task-followup", "impl": "vikunja-implement"} {
		storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
			VALUES ($1, $2, $1, $3, jsonb_build_object('task_id', 7), '{}', 'active')`, name, family, inbox)
	}
	led := s.Ledger(ctx)
	got := led.TaskRuns(7, []run.Family{run.TaskFollowUp})
	if led.Err != nil || len(got) != 2 || got[0].Name != "new" || got[1].Name != "old" ||
		got[0].Family != run.TaskFollowUp || got[1].Family != run.TaskFollowUp {
		t.Fatalf("TaskRuns = %+v (%v), want new and old, both task-followup", got, led.Err)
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
	if want := gordonIDOf(t, dbURL, 5) + 1; led.Err != nil || got.GordonID != want {
		t.Fatalf("RunTask(6) = %+v (%v), want Gordon id %d", got, led.Err, want)
	}
}
