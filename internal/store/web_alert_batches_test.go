package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestAlertBatchesHiddenFromTaskLists(t *testing.T) {
	_, web, dbURL := webStore(t)
	const project = "batch-only"
	var batch int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key)
 VALUES ($1, 'Alert triage: example', 'backlog', 'do', $2) RETURNING id`,
		[]any{project, store.CreateKey(store.AlertCreateKind, "41")}, &batch)
	for _, status := range []store.TaskStatus{store.StatusBacklog, store.StatusRunning, store.StatusWaitingOnYou, store.StatusDone} {
		storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, batch, string(status))
		for _, actionable := range []bool{false, true} {
			views, totals, err := web.Tasks(ctx, store.TaskQuery{Project: project, Statuses: []store.TaskStatus{status}, Limit: 10, Actionable: actionable})
			if err != nil || len(views) != 0 || len(totals) != 0 {
				t.Fatalf("Tasks(%s, actionable=%v) = %+v, %v, %v; want none", status, actionable, views, totals, err)
			}
		}
	}
	for _, q := range []store.TaskSearch{{Words: []string{"example"}, Limit: 10}, {ID: batch, Limit: 10}} {
		views, err := web.SearchTasks(ctx, q)
		if err != nil || len(views) != 0 {
			t.Fatalf("SearchTasks(%+v) = %+v, %v; want none", q, views, err)
		}
	}
	projects, err := web.TaskProjects(ctx)
	if err != nil || !reflect.DeepEqual(projects, []string{"gordon"}) {
		t.Fatalf("TaskProjects = %v, %v; want [gordon]", projects, err)
	}
	marks, err := web.ProjectMarks(ctx, nil)
	if err != nil || !reflect.DeepEqual(marks, []store.ProjectMark{{Project: "gordon"}}) {
		t.Fatalf("ProjectMarks = %+v, %v; want gordon only", marks, err)
	}
	if _, err := web.MarkProject(ctx, project, store.MarkFavorite, true, marker, nil); !errors.Is(err, store.ErrNoProject) || err.Error() != "no listed task or configuration has this project" {
		t.Fatalf("MarkProject = %v, want ErrNoProject", err)
	}
	if _, err := web.MarkProject(ctx, project, store.MarkFavorite, true, marker, []string{project}); err != nil {
		t.Fatalf("MarkProject configured batch project = %v", err)
	}
	checkBatchDirectReads(t, web, dbURL, batch)
}

func checkBatchDirectReads(t *testing.T, web *store.Store, dbURL string, batch int64) {
	t.Helper()
	view, err := web.TaskView(ctx, batch)
	if err != nil || view.ID != batch || view.Row.Title != "Alert triage: example" || view.Row.Status != store.StatusDone {
		t.Fatalf("TaskView = %+v, %v; want completed batch", view, err)
	}
	var task int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM tasks WHERE task_key = 101`, nil, &task)
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id) VALUES ($1, 'related', $2)`, task, batch)
	related, err := web.RelatedViews(ctx, task)
	if err != nil || len(related) != 1 || related[0].Kind != store.RelatedRelated || related[0].Task.ID != batch {
		t.Fatalf("RelatedViews = %+v, %v; want batch relation", related, err)
	}
}

func TestOrdinaryTasksWithSimilarCreateKeysStayListed(t *testing.T) {
	_, web, dbURL := webStore(t)
	const project = "ordinary"
	storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key) VALUES
 ($1, 'ordinary', 'backlog', 'do', NULL),
 ($1, 'ordinary', 'backlog', 'do', 'task:alert-batch:41'),
 ($1, 'ordinary', 'backlog', 'do', 'alert-batches:41')`, project)
	views, totals, err := web.Tasks(ctx, store.TaskQuery{Project: project, Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil || len(views) != 3 || totals[store.TaskLane{Status: store.StatusBacklog}] != 3 {
		t.Fatalf("Tasks = %+v, %v, %v; want three ordinary tasks", views, totals, err)
	}
	found, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{"ordinary"}, Limit: 10})
	if err != nil || len(found) != 3 {
		t.Fatalf("SearchTasks = %+v, %v; want three ordinary tasks", found, err)
	}
}
