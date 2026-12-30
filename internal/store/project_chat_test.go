package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestProjectChatTaskCreatedOnce: the first read creates the project's
// chat task (Gordon-only, backlog, ask, titled after the project), a
// later read answers the same one, and each project has its own.
func TestProjectChatTaskCreatedOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	first, err := s.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.ProjectChatTask(ctx, "sillage")
	if err != nil || again != first {
		t.Fatalf("second read = %d, %v; want %d", again, err, first)
	}
	other, err := s.ProjectChatTask(ctx, "gordon")
	if err != nil || other == first {
		t.Fatalf("gordon's chat = %d, %v; want a task other than %d", other, err, first)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = $1 AND project = 'sillage'
		AND title = 'sillage chat' AND status = 'backlog' AND mode = 'ask' AND origin = 'project-chat'`, first); n != 1 {
		t.Fatal("sillage's chat task is not a backlog ask task of origin project-chat titled 'sillage chat'")
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE origin = 'project-chat'`); n != 2 {
		t.Fatalf("%d project chat tasks, want 2", n)
	}
}

// TestProjectChatTaskLeftOutOfLists: the board and the inbox, the search
// (by word and by its id) and the project lists never show a project's
// chat task, nor take its project from it.
func TestProjectChatTaskLeftOutOfLists(t *testing.T) {
	s, _ := storetest.Open(t)
	id, err := s.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	views, totals, err := s.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil || len(views) != 0 || len(totals) != 0 {
		t.Fatalf("Tasks = %+v, %v, %v; want none", views, totals, err)
	}
	found, err := s.SearchTasks(ctx, store.TaskSearch{Words: []string{"chat"}, ID: id, Limit: 10})
	if err != nil || len(found) != 0 {
		t.Fatalf("SearchTasks = %+v, %v; want none", found, err)
	}
	projects, err := s.TaskProjects(ctx)
	if err != nil || slices.Contains(projects, "sillage") {
		t.Fatalf("TaskProjects = %v, %v; want no sillage", projects, err)
	}
}

// TestProjectChatTaskStatusNeverWritten: neither a status change nor a
// close writes a project chat task's status.
func TestProjectChatTaskStatusNeverWritten(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id, err := s.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeRunStatus(ctx, "", 0, route.StatusChange{TaskID: id, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseGordonTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = $1 AND status = 'backlog'`, id); n != 1 {
		t.Fatal("the project chat task's status changed, want it backlog")
	}
}

// TestProjectChatTaskOnePerProject: the database refuses a second chat
// task in a project.
func TestProjectChatTaskOnePerProject(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.ProjectChatTask(ctx, "sillage"); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `INSERT INTO tasks (project, title, status, mode, origin)
		VALUES ('sillage', 'again', 'backlog', 'ask', 'project-chat')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != uniqueViolation {
		t.Fatalf("second chat task insert = %v, want a unique violation", err)
	}
}

// TestGrantProjectChatTask: the web role creates and reads a project's
// chat task through the function, though it inserts no task; the
// receiver and the worker may not call it, and a web role reused as a
// worker loses it.
func TestGrantProjectChatTask(t *testing.T) {
	owner, web, dbURL, name := webRole(t)
	id, err := web.ProjectChatTask(ctx, "sillage")
	if err != nil || id == 0 {
		t.Fatalf("web ProjectChatTask = %d, %v", id, err)
	}
	if _, err := roleConn(t, dbURL, name).Exec(ctx, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('sillage', 'x', 'backlog', 'ask')`); !denied(err) {
		t.Fatalf("web task insert = %v, want permission denied", err)
	}
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker, Web: name}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{receiver, worker} {
		if _, err := roleConn(t, dbURL, r).Exec(ctx, `SELECT project_chat_task('sillage')`); !denied(err) {
			t.Errorf("%s: project_chat_task = %v, want permission denied", r, err)
		}
	}
	if err := owner.Grant(ctx, store.Roles{Worker: name}); err != nil {
		t.Fatal(err)
	}
	if _, err := roleConn(t, dbURL, name).Exec(ctx, `SELECT project_chat_task('sillage')`); !denied(err) {
		t.Fatalf("former web role: project_chat_task = %v, want permission denied", err)
	}
}

// uniqueViolation is PostgreSQL's unique_violation SQLSTATE.
const uniqueViolation = "23505"
