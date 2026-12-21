package store_test

import (
	"fmt"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const alertBatchLinksMigration = "202612200417_alert_batch_links.sql"

func TestAlertBatchLinksBackfill(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, alertBatchLinksMigration); err != nil {
		t.Fatal(err)
	}
	const cause = "alert/Pod_Crash/apps/web"
	old := linkBatch(t, dbURL, "alert-batch:old", "2026-12-01T00:00:00Z", cause)
	latest := linkBatch(t, dbURL, "alert-batch:new", "2026-12-02T00:00:00Z", cause)
	future := linkBatch(t, dbURL, "alert-batch:future", "2026-12-04T00:00:00Z", cause)
	create := func(description, at string, labelled, deleted bool) int64 {
		var id int64
		storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, description, created_at, deleted_at)
   VALUES ('gordon', 'Fix', 'do', 'backlog', $1, $2, CASE WHEN $3 THEN $2::timestamptz END) RETURNING id`,
			[]any{description, at, deleted}, &id)
		if labelled {
			storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, $2, 'gordon')`, id, route.ClusterTriageLabel)
		}
		return id
	}
	second := create(cause, "2026-12-03T00:00:00Z", true, false)
	storetest.Exec(t, dbURL, `UPDATE task_labels SET created_by = 'triage-agent' WHERE task_id = $1`, second)
	matching := create("<code>"+cause+"</code>", "2026-12-03T00:00:00Z", true, false)
	create(cause+"-api", "2026-12-03T00:00:00Z", true, false)
	create("prefix/"+cause, "2026-12-03T00:00:00Z", true, false)
	create(cause, "2026-12-03T00:00:00Z", false, false)
	create(cause, "2026-12-03T00:00:00Z", true, true)
	create(cause, "2026-11-30T00:00:00Z", true, false)
	// Existing relation and notice must survive a backfill unchanged.
	if _, err := s.SetKeyedRelation(ctx, matching, store.RelationActionRelated, latest, false); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("gordon/alert-triage-task/%d/%d", latest, matching)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, body, key)
  VALUES ($1, 'gordon', 'notice', 'gordon', 'alert-triage-task', 'Existing result', $2)`, latest, key)
	assertBackfillHasCauseIndex(t, dbURL)
	for range 2 {
		if _, err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, batch := range []int64{old, future} {
		if got, err := s.RelatedViews(ctx, batch); err != nil || len(got) != 0 {
			t.Fatalf("batch %d = %+v, %v", batch, got, err)
		}
	}
	got, err := s.RelatedViews(ctx, latest)
	if err != nil || len(got) != 2 || got[0].Task.ID != second || got[1].Task.ID != matching || got[0].Kind != store.RelatedRelated || got[1].Kind != store.RelatedRelated {
		t.Fatalf("relations = %+v, %v", got, err)
	}
	var body string
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE key = $1`, []any{key}, &body)
	if body != "Existing result" {
		t.Fatalf("body = %q", body)
	}
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE key = $1`,
		[]any{fmt.Sprintf("gordon/alert-triage-task/%d/%d", latest, second)}, &body)
	if want := fmt.Sprintf("Triage task for this batch: [task %d](/tasks/%d).", second, second); body != want {
		t.Fatalf("new notice = %q, want %q", body, want)
	}
	var author string
	storetest.QueryRow(t, dbURL, `SELECT author FROM transcript_entries WHERE key = $1`,
		[]any{fmt.Sprintf("gordon/alert-triage-task/%d/%d", latest, second)}, &author)
	if author != "triage-agent" {
		t.Fatalf("author = %q, want triage-agent", author)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE detail = 'alert-triage-task'`); n != 2 {
		t.Fatalf("notices = %d", n)
	}
}

func TestAlertBatchLinksBackfillIgnoresMissingBatchTasks(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, alertBatchLinksMigration); err != nil {
		t.Fatal(err)
	}
	const cause = "alert/Crash/apps/web"
	const orphanCause = "alert/Down/apps/db"
	const missingBatchTask = 9000000
	batch := linkBatch(t, dbURL, "alert-batch:valid", "2026-12-01T00:00:00Z", cause)
	storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes)
  VALUES ('2026-12-02T00:00:00Z', $1, $2)`, missingBatchTask, []string{cause, orphanCause})
	var task int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, description, created_at)
  VALUES ('gordon', 'Fix', 'do', 'backlog', $1, '2026-12-03T00:00:00Z') RETURNING id`,
		[]any{cause + " " + orphanCause}, &task)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
  VALUES ($1, $2, 'gordon')`, task, route.ClusterTriageLabel)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.RelatedViews(ctx, batch)
	if err != nil || len(got) != 1 || got[0].Kind != store.RelatedRelated || got[0].Task.ID != task {
		t.Fatalf("relations = %+v, %v", got, err)
	}
	var body string
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE key = $1`,
		[]any{fmt.Sprintf("gordon/alert-triage-task/%d/%d", batch, task)}, &body)
	if want := fmt.Sprintf("Triage task for this batch: [task %d](/tasks/%d).", task, task); body != want {
		t.Fatalf("notice = %q, want %q", body, want)
	}
	if n := notices(t, dbURL, missingBatchTask, "alert-triage-task"); n != 0 {
		t.Fatalf("orphan notices = %d", n)
	}
}

// Fail the backfill itself if its supporting index was deferred until later.
func assertBackfillHasCauseIndex(t *testing.T, dbURL string) {
	t.Helper()
	storetest.Exec(t, dbURL, `CREATE FUNCTION require_alert_cause_index() RETURNS trigger
  LANGUAGE plpgsql AS $$
  BEGIN
    IF NOT EXISTS (
      SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('alert_batches_causes') AND indisvalid
    ) THEN
      RAISE EXCEPTION 'cause index missing during backfill';
    END IF;
    RETURN NEW;
  END $$;
  CREATE TRIGGER require_alert_cause_index BEFORE INSERT ON task_relations
    FOR EACH ROW EXECUTE FUNCTION require_alert_cause_index()`)
}

func TestAlertBatchLinksBackfillSkipsSelfBeforeSelectingLatest(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, "202612200515_alert_batch_self_fallback.sql"); err != nil {
		t.Fatal(err)
	}
	const cause = "alert/Crash/apps/web"
	const selfOnly = "alert/Self/apps/only"
	old := linkBatch(t, dbURL, "alert-batch:old", "2026-11-30T00:00:00Z", cause)
	latest := linkBatch(t, dbURL, "alert-batch:latest", "2026-12-01T00:00:00Z", cause)
	id := linkBatch(t, dbURL, "alert-batch:self", "2026-12-02T00:00:00Z", cause, selfOnly)
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = $2,
 created_at = '2026-12-03T00:00:00Z' WHERE id = $1`, id, cause+" "+selfOnly)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
 VALUES ($1, 'cluster-triage', 'alice')`, id)
	for range 2 {
		if _, err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RelatedViews(ctx, id)
	if err != nil || len(got) != 1 || got[0].Task.ID != latest || got[0].Kind != store.RelatedRelated {
		t.Fatalf("relations = %+v, %v; want batch %d", got, err, latest)
	}
	for _, batch := range []int64{old, id} {
		if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND detail = 'alert-triage-task'`, batch); n != 0 {
			t.Fatalf("batch %d notices = %d, want 0", batch, n)
		}
	}
	var author string
	storetest.QueryRow(t, dbURL, `SELECT author FROM transcript_entries WHERE key = $1`,
		[]any{fmt.Sprintf("gordon/alert-triage-task/%d/%d", latest, id)}, &author)
	if author != "alice" {
		t.Fatalf("author = %q, want alice", author)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND detail = 'alert-triage-task'`, latest); n != 1 {
		t.Fatalf("latest notices = %d, want 1", n)
	}
}

type selfFallbackCase struct {
	name        string
	ownCause    string
	deleted     bool
	unlabelled  bool
	futureSelf  bool
	futureBatch bool
	orphanBatch bool
}

func TestAlertBatchSelfFallbackSkipsIneligibleTasks(t *testing.T) {
	const cause = "alert/Crash/apps/web"
	const unrelatedCause = "alert/Down/apps/db"
	for _, tc := range []selfFallbackCase{
		{name: "cause absent from own batch", ownCause: unrelatedCause},
		{name: "deleted triage task", ownCause: cause, deleted: true},
		{name: "unlabelled triage task", ownCause: cause, unlabelled: true},
		{name: "self batch after task", ownCause: cause, futureSelf: true},
		{name: "candidate batch after task", ownCause: cause, futureBatch: true},
		{name: "candidate task missing", ownCause: cause, orphanBatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dbURL := storetest.Database(t)
			s, err := store.Open(ctx, dbURL)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.MigrateV2Before(ctx, "202612200515_alert_batch_self_fallback.sql"); err != nil {
				t.Fatal(err)
			}
			seedIneligibleSelfFallback(t, dbURL, cause, tc)
			if _, err := s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			if n := count(t, dbURL, `SELECT count(*) FROM task_relations`); n != 0 {
				t.Fatalf("relations = %d, want 0", n)
			}
			if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE detail = 'alert-triage-task'`); n != 0 {
				t.Fatalf("notices = %d, want 0", n)
			}
		})
	}
}

func seedIneligibleSelfFallback(t *testing.T, dbURL, cause string, tc selfFallbackCase) {
	t.Helper()
	const future = "2026-12-04T00:00:00Z"
	const missingBatchTask = 9000000
	batchAt := "2026-12-01T00:00:00Z"
	if tc.futureBatch {
		batchAt = future
	}
	if tc.orphanBatch {
		storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes)
 VALUES ($1, $2, $3)`, batchAt, missingBatchTask, []string{cause})
	} else {
		linkBatch(t, dbURL, "alert-batch:candidate", batchAt, cause)
	}
	selfAt := "2026-12-02T00:00:00Z"
	if tc.futureSelf {
		selfAt = future
	}
	id := linkBatch(t, dbURL, "alert-batch:self", selfAt, tc.ownCause)
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = $2,
 created_at = '2026-12-03T00:00:00Z',
 deleted_at = CASE WHEN $3 THEN $4::timestamptz END WHERE id = $1`, id, cause, tc.deleted, future)
	if !tc.unlabelled {
		storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
 VALUES ($1, 'cluster-triage', 'alice')`, id)
	}
}
