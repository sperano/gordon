package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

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

// A missing batch task must roll back the new task, its other relation,
// and the notice already written in the same create transaction.
func TestCreateTriageTaskLinkFailureRollsBack(t *testing.T) {
	s, dbURL := storetest.Open(t)
	const missingBatchTask = 9000000
	batch := linkBatch(t, dbURL, "alert-batch:1", "2026-12-01T00:00:00Z", "alert/Crash/apps/web")
	storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes)
  VALUES ('2026-12-01T00:00:00Z', $1, ARRAY['alert/Down/apps/db'])`, missingBatchTask)
	desc := "alert/Crash/apps/web alert/Down/apps/db"
	_, created, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "task:rollback",
		Row:    store.TaskRow{Project: "gordon", Title: "T", Description: &desc},
		Labels: []store.TaskLabel{{Title: route.ClusterTriageLabel, CreatedBy: alertAuthor}}})
	if created || !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("create = %v, %v; want ErrNoTask", created, err)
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
