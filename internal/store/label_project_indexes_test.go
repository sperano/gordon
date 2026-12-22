package store_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const labelProjectIndexesMigration = "202612220126_label_project_indexes.sql"

const (
	// planProjects spreads the planTasks tasks over that many projects.
	planProjects = 50
	// triageEvery puts the triage label on every triageEvery-th task;
	// every task carries planOtherLabel.
	triageEvery    = 100
	planLabel      = "cluster-triage"
	planOtherLabel = "other"
	// planAlertProject holds only alert batch tasks: not a listed project.
	planAlertProject = "alerts"
	planKey          = "alert/A/ns/web"
	planPushMark     = "gordon:push-task=docs@"
)

// seedLabelPlanTables fills tasks over planProjects projects (p00, p01,
// ...), every one labelled planOtherLabel and every triageEvery-th one
// planLabel, plus planAlertProject's alert batch tasks, and analyzes
// both tables.
func seedLabelPlanTables(t *testing.T) string {
	t.Helper()
	_, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode, description)
		OVERRIDING SYSTEM VALUE
		SELECT i, 'p' || lpad((i % $2::int)::text, 2, '0'), '', 'backlog', 'do', 'cause ' || $3 || ' ' || i
		FROM generate_series(1, $1::int) i`, planTasks, planProjects, planKey)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode, create_key)
		OVERRIDING SYSTEM VALUE
		SELECT i, $2, '', 'done', 'do', $3 || ':' || i FROM generate_series($1::int + 1, $1::int + 10) i`,
		planTasks, planAlertProject, store.AlertCreateKind)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title) SELECT id, $1 FROM tasks`, planOtherLabel)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title)
		SELECT id, $1 FROM tasks WHERE id % $2::int = 0`, planLabel, triageEvery)
	storetest.Exec(t, dbURL, `ANALYZE tasks, task_labels`)
	return dbURL
}

// TestLabelReadsStartFromTheLabel: the reads of one label's tasks find
// them by task_labels_title and read only their rows of tasks, never
// testing every task's description.
func TestLabelReadsStartFromTheLabel(t *testing.T) {
	dbURL := seedLabelPlanTables(t)
	keys := []string{planKey}
	closed := []string{string(store.StatusDone), string(store.StatusWontDo)}
	for name, plan := range map[string][]planNode{
		"triageTasks":         explain(t, dbURL, store.TriageTasksQuery, planLabel, keys),
		"foundTriageTasks":    explain(t, dbURL, store.FoundTriageTasksQuery, planLabel, keys, closed),
		"GordonTasksLabelled": explain(t, dbURL, store.LabelledTasksQuery, planLabel, planKey),
	} {
		if !readsIndex(plan, "task_labels_title") || scansSeq(plan, "tasks") {
			t.Errorf("%s plan = %+v, want the label read by task_labels_title and no scan of tasks", name, plan)
		}
	}
}

// TestProjectReadsUseTheProjectIndex: one project's tasks and the list
// of projects are read from tasks_project, not by scanning tasks.
func TestProjectReadsUseTheProjectIndex(t *testing.T) {
	dbURL := seedLabelPlanTables(t)
	for name, plan := range map[string][]planNode{
		"PushRuleTasks": explain(t, dbURL, store.PushRuleTasksQuery, "p07", planPushMark, store.CreatePushTask, false, 2),
		"TaskProjects":  explain(t, dbURL, store.TaskProjectsQuery),
	} {
		if !readsIndex(plan, "tasks_project") || scansSeq(plan, "tasks") {
			t.Errorf("%s plan = %+v, want tasks read by tasks_project", name, plan)
		}
	}
}

// TestTaskProjectsWalksEveryListedProject: the walk over tasks_project
// returns each project with a listed task once, in order, and skips a
// project whose tasks are all alert batches.
func TestTaskProjectsWalksEveryListedProject(t *testing.T) {
	dbURL := seedLabelPlanTables(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.TaskProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, planProjects)
	for i := range want {
		want[i] = fmt.Sprintf("p%02d", i)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TaskProjects = %v, want %v", got, want)
	}
}

// TestLabelProjectIndexesLockTimeoutCanRetry: the migration gives up on
// a table a writer holds, and the next run builds both indexes.
func TestLabelProjectIndexesLockTimeoutCanRetry(t *testing.T) {
	const lockNotAvailable = "55P03"
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, labelProjectIndexesMigration); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE task_labels IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	guarded, cancel := context.WithTimeout(ctx, lockWaitGuard)
	defer cancel()
	_, err = s.Migrate(guarded)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != lockNotAvailable {
		t.Fatalf("migration = %v, want lock_not_available", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{"task_labels_title", "tasks_project"} {
		var valid bool
		storetest.QueryRow(t, dbURL, `SELECT indisvalid FROM pg_index WHERE indexrelid = $1::regclass`,
			[]any{index}, &valid)
		if !valid {
			t.Errorf("index %s is invalid", index)
		}
	}
}
