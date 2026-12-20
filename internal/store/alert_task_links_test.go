package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func linkBatch(t *testing.T, dbURL, key, at string, causes ...string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status, create_key)
  VALUES ('hollingsworth', 'Batch', 'do', 'running', $1) RETURNING id`, []any{key}, &id)
	storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes) VALUES ($1, $2, $3)`, at, id, causes)
	return id
}

func TestCreateTriageTaskLinksLatestMatchingBatchesOnce(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	s := workerStore(t, owner, dbURL)
	const cause = "alert/Crash/apps/web"
	old := linkBatch(t, dbURL, "alert-batch:old", "2026-12-01T00:00:00Z", cause)
	latest := linkBatch(t, dbURL, "alert-batch:new", "2026-12-02T00:00:00Z", cause, "alert/Crash/apps/other")
	other := linkBatch(t, dbURL, "alert-batch:other", "2026-12-02T00:00:00Z", "alert/Down/apps/db")
	description := "<p><code>" + cause + "</code>, alert/Crash/apps/other and alert/Down/apps/db</p>"
	nt := store.NewGordonTask{CreateKey: "task:triage", Row: store.TaskRow{Project: "gordon", Title: "Fix cause", Description: &description},
		Labels: []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: "gordon"}}}
	id, created, err := s.CreateGordonTask(ctx, nt)
	if err != nil || !created {
		t.Fatalf("create = %d, %v, %v", id, created, err)
	}
	if again, created, err := s.CreateGordonTask(ctx, nt); err != nil || created || again != id {
		t.Fatalf("retry = %d, %v, %v", again, created, err)
	}
	for _, batch := range []int64{latest, other} {
		got, err := s.RelatedViews(ctx, batch)
		if err != nil || len(got) != 1 || got[0].Kind != store.RelatedRelated || got[0].Task.ID != id {
			t.Fatalf("batch %d relations = %+v, %v", batch, got, err)
		}
		var bodies []string
		storetest.QueryRow(t, dbURL, `SELECT array_agg(body ORDER BY id) FROM transcript_entries
   WHERE task_key = $1 AND detail = 'alert-triage-task'`, []any{batch}, &bodies)
		want := []string{fmt.Sprintf("Triage task for this batch: [task %d](/tasks/%d).", id, id)}
		if !reflect.DeepEqual(bodies, want) {
			t.Fatalf("bodies = %q, want %q", bodies, want)
		}
	}
	if got, err := s.RelatedViews(ctx, old); err != nil || len(got) != 0 {
		t.Fatalf("older batch = %+v, %v", got, err)
	}
}

func TestCreateTriageTaskDoesNotLinkUnrelatedWork(t *testing.T) {
	for _, tc := range []struct {
		name        string
		description *string
		labelled    bool
	}{
		{"ordinary", store.FillDescription("alert/Crash/apps/web"), false},
		{"no description", nil, true},
		{"no tokens", store.FillDescription(" ,! "), true},
		{"longer key", store.FillDescription("alert/Crash/apps/web-api"), true},
		{"prefixed key", store.FillDescription("prefix/alert/Crash/apps/web"), true},
		{"other cause", store.FillDescription("alert/Down/apps/db"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			batch := linkBatch(t, dbURL, "alert-batch:1", "2026-12-01T00:00:00Z", "alert/Crash/apps/web")
			nt := store.NewGordonTask{CreateKey: "task:triage", Row: store.TaskRow{Project: "gordon", Title: "T", Description: tc.description}}
			if tc.labelled {
				nt.Labels = []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: "gordon"}}
			}
			if _, _, err := s.CreateGordonTask(ctx, nt); err != nil {
				t.Fatal(err)
			}
			if got, err := s.RelatedViews(ctx, batch); err != nil || len(got) != 0 {
				t.Fatalf("relations = %+v, %v", got, err)
			}
			if n := notices(t, dbURL, batch, "alert-triage-task"); n != 0 {
				t.Fatalf("notices = %d", n)
			}
		})
	}
}

// A failed relation must roll back the new task, its other relation,
// and the notice already written in the same create transaction.
func TestCreateTriageTaskLinkFailureRollsBack(t *testing.T) {
	s, dbURL := storetest.Open(t)
	batch := linkBatch(t, dbURL, "alert-batch:1", "2026-12-01T00:00:00Z", "alert/Crash/apps/web")
	failing := linkBatch(t, dbURL, "alert-batch:failure", "2026-12-01T00:00:00Z", "alert/Down/apps/db")
	storetest.Exec(t, dbURL, fmt.Sprintf(`ALTER TABLE task_relations ADD CONSTRAINT reject_test_batch
 CHECK (task_id <> %d AND other_id <> %d)`, failing, failing))
	desc := "alert/Crash/apps/web alert/Down/apps/db"
	_, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:rollback",
		Row:    store.TaskRow{Project: "gordon", Title: "T", Description: &desc},
		Labels: []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: alertAuthor}}})
	var pgErr *pgconn.PgError
	const checkViolation = "23514"
	if created || !errors.As(err, &pgErr) || pgErr.Code != checkViolation || pgErr.ConstraintName != "reject_test_batch" {
		t.Fatalf("create = %v, %v; want reject_test_batch check violation", created, err)
	}
	if _, ok, err := s.GordonTaskByCreateKey(ctx, "task:rollback"); err != nil || ok {
		t.Fatalf("rolled back task = %v, %v", ok, err)
	}
	if got, err := s.RelatedViews(ctx, batch); err != nil || len(got) != 0 {
		t.Fatalf("relations = %+v, %v", got, err)
	}
	if n := notices(t, dbURL, batch, "alert-triage-task"); n != 0 {
		t.Fatalf("notices = %d", n)
	}
}

// Simulate an old worker committing after the backfill, then a new worker
// retrying after a later batch and with a different request payload.
func TestCreateTriageTaskRetryRepairsStoredTaskLinks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	s := workerStore(t, owner, dbURL)
	const cause = "alert/Pod_Crash/apps/web"
	batch := linkBatch(t, dbURL, "alert-batch:original", "2026-12-01T00:00:00Z", cause)
	later := linkBatch(t, dbURL, "alert-batch:later", "2026-12-03T00:00:00Z", cause)
	const key = "task:old-worker"
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks
      (project, title, mode, status, create_key, description, created_at)
      VALUES ('gordon', 'Fix', 'do', 'backlog', $1, $2, '2026-12-02T00:00:00Z') RETURNING id`,
		[]any{key, "<code>" + cause + "</code>"}, &id)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
      VALUES ($1, 'cluster-triage', 'gordon')`, id)
	for range 2 {
		got, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{
			CreateKey: key, Row: store.TaskRow{Project: "gordon", Title: "Different request"}})
		if err != nil || created || got != id {
			t.Fatalf("retry = %d, %v, %v; want %d, false, nil", got, created, err, id)
		}
	}
	got, err := s.RelatedViews(ctx, batch)
	if err != nil || len(got) != 1 || got[0].Task.ID != id || got[0].Kind != store.RelatedRelated {
		t.Fatalf("repaired relations = %+v, %v", got, err)
	}
	if n := notices(t, dbURL, batch, "alert-triage-task"); n != 1 {
		t.Fatalf("notices = %d, want 1", n)
	}
	if got, err := s.RelatedViews(ctx, later); err != nil || len(got) != 0 {
		t.Fatalf("later batch = %+v, %v", got, err)
	}
}

func TestCreateTriageTaskSkipsMissingBatchTasks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	s := workerStore(t, owner, dbURL)
	const cause = "alert/Crash/apps/web"
	const orphanCause = "alert/Down/apps/db"
	const missingTask = 9000000
	batch := linkBatch(t, dbURL, "alert-batch:valid", "2026-12-01T00:00:00Z", cause)
	storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes)
 VALUES ('2026-12-02T00:00:00Z', $1, $2)`, missingTask, []string{cause, orphanCause})
	description := cause + " " + orphanCause
	id, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:orphan",
		Row:    store.TaskRow{Project: "gordon", Title: "Fix", Description: &description},
		Labels: []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: alertAuthor}}})
	if err != nil || !created {
		t.Fatalf("create = %d, %v, %v", id, created, err)
	}
	got, err := s.RelatedViews(ctx, id)
	if err != nil || len(got) != 1 || got[0].Task.ID != batch || got[0].Kind != store.RelatedRelated {
		t.Fatalf("relations = %+v, %v; want batch %d", got, err, batch)
	}
	if n := notices(t, dbURL, batch, "alert-triage-task"); n != 1 {
		t.Fatalf("notices = %d, want 1", n)
	}
	if n := notices(t, dbURL, missingTask, "alert-triage-task"); n != 0 {
		t.Fatalf("orphan notices = %d", n)
	}
}

func TestCreateTriageTaskRetrySkipsDeletedTask(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	s := workerStore(t, owner, dbURL)
	const cause = "alert/Crash/apps/web"
	const key = "task:deleted"
	batch := linkBatch(t, dbURL, "alert-batch:valid", "2026-12-01T00:00:00Z", cause)
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks
 (project, title, mode, status, create_key, description, created_at, deleted_at)
 VALUES ('gordon', 'Fix', 'do', 'backlog', $1, $2, '2026-12-02T00:00:00Z', '2026-12-03T00:00:00Z') RETURNING id`, []any{key, cause}, &id)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
 VALUES ($1, 'cluster-triage', 'gordon')`, id)
	got, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: key,
		Row:    store.TaskRow{Project: "gordon", Title: "Retry", Description: store.FillDescription(cause)},
		Labels: []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: alertAuthor}}})
	if err != nil || created || got != id {
		t.Fatalf("retry = %d, %v, %v; want %d, false, nil", got, created, err, id)
	}
	var relations int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM task_relations WHERE task_id = $1 OR other_id = $1`, []any{id}, &relations)
	if relations != 0 {
		t.Fatalf("relations = %d", relations)
	}
	if n := notices(t, dbURL, batch, "alert-triage-task"); n != 0 {
		t.Fatalf("notices = %d", n)
	}
}

func TestCreateTriageTaskRetrySkipsSelfBatch(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	s := workerStore(t, owner, dbURL)
	const cause = "alert/Crash/apps/web"
	const otherCause = "alert/Down/apps/db"
	const key = "alert-batch:self"
	const selfOnly = "alert/Self/apps/only"
	older := linkBatch(t, dbURL, "alert-batch:older", "2026-11-30T00:00:00Z", cause)
	id := linkBatch(t, dbURL, key, "2026-12-01T00:00:00Z", cause, selfOnly)
	other := linkBatch(t, dbURL, "alert-batch:other", "2026-12-01T00:00:00Z", otherCause)
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = $2,
 created_at = '2026-12-02T00:00:00Z' WHERE id = $1`, id, cause+" "+otherCause+" "+selfOnly)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by)
 VALUES ($1, 'cluster-triage', 'gordon')`, id)
	for range 2 {
		got, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: key,
			Row: store.TaskRow{Project: "hollingsworth", Title: "Retry"}})
		if err != nil || created || got != id {
			t.Fatalf("retry = %d, %v, %v; want %d, false, nil", got, created, err, id)
		}
	}
	got, err := s.RelatedViews(ctx, id)
	if err != nil || len(got) != 2 || got[0].Task.ID != older || got[1].Task.ID != other || got[0].Kind != store.RelatedRelated || got[1].Kind != store.RelatedRelated {
		t.Fatalf("relations = %+v, %v; want batches %d and %d", got, err, older, other)
	}
	if n := notices(t, dbURL, id, "alert-triage-task"); n != 0 {
		t.Fatalf("self notices = %d, want 0", n)
	}
	if n := notices(t, dbURL, older, "alert-triage-task"); n != 1 {
		t.Fatalf("older notices = %d, want 1", n)
	}
	if n := notices(t, dbURL, other, "alert-triage-task"); n != 1 {
		t.Fatalf("other notices = %d, want 1", n)
	}
}
