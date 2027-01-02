package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// opsTargetMigration is the migration adding tasks.ops_target.
const opsTargetMigration = "202612170634_task_ops_target.sql"

// modeOf reads Gordon id's mode and ops target, failing the test on an
// error.
func modeOf(t *testing.T, s *store.Store, key int64) (store.TaskMode, string) {
	t.Helper()
	mode, target, err := s.TaskModeOf(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	return mode, target
}

// TestSetTaskMode: the owner's set-mode writes the mode and the ops
// target, back to do clears the target, a later set-mode queued after it
// supersedes it, and a task without a row has nothing written.
func TestSetTaskMode(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:mode")
	target := string(action.Task(id))
	key := seedAction(t, dbURL, action.SetMode, target, "c1", store.ActionRunning, "")
	if superseded, err := s.SetTaskMode(ctx, target, key, id, store.ModeOps, "aws"); err != nil || superseded {
		t.Fatalf("SetTaskMode = %v, %v; want written", superseded, err)
	}
	if mode, got := modeOf(t, s, id); mode != store.ModeOps || got != "aws" {
		t.Fatalf("mode %q target %q, want ops aws", mode, got)
	}
	g, ok, err := s.GordonTaskByID(ctx, id)
	if err != nil || !ok || g.Row.Mode != store.ModeOps || g.Row.OpsTarget != "aws" {
		t.Fatalf("GordonTaskByID = %+v, %v, %v; want ops aws", g.Row, ok, err)
	}
	if superseded, err := s.SetTaskMode(ctx, target, key, id, store.ModeDo, ""); err != nil || superseded {
		t.Fatalf("SetTaskMode to do = %v, %v", superseded, err)
	}
	if mode, got := modeOf(t, s, id); mode != store.ModeDo || got != "" {
		t.Fatalf("mode %q target %q, want do and none", mode, got)
	}
	seedAction(t, dbURL, action.SetMode, target, "c2", store.ActionPending, "")
	if superseded, err := s.SetTaskMode(ctx, target, key, id, store.ModeOps, "cluster"); err != nil || !superseded {
		t.Fatalf("SetTaskMode under a later one = %v, %v; want superseded", superseded, err)
	}
	if mode, _ := modeOf(t, s, id); mode != store.ModeDo {
		t.Fatalf("superseded set-mode wrote %q", mode)
	}
	if _, err := s.SetTaskMode(ctx, "task/999", "k", 999, store.ModeOps, "aws"); err != nil {
		t.Errorf("SetTaskMode without a row = %v, want nothing written", err)
	}
	if _, _, err := s.TaskModeOf(ctx, 999); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("TaskModeOf without a row = %v, want ErrNoTaskRow", err)
	}
}

// TestSetTaskModeByID: set-mode and its reads address the row by its
// Gordon id.
func TestSetTaskModeByID(t *testing.T) {
	s, dbURL := storetest.Open(t)
	const id int64 = 4242
	storetest.Task(t, dbURL, id, "gordon")
	target := string(action.Task(id))
	key := seedAction(t, dbURL, action.SetMode, target, "c1", store.ActionRunning, "")
	if superseded, err := s.SetTaskMode(ctx, target, key, id, store.ModeOps, "aws"); err != nil || superseded {
		t.Fatalf("SetTaskMode = %v, %v; want written", superseded, err)
	}
	if mode, got := modeOf(t, s, id); mode != store.ModeOps || got != "aws" {
		t.Fatalf("mode %q target %q, want ops aws", mode, got)
	}
	g, ok, err := s.GordonTaskByID(ctx, id)
	if err != nil || !ok || g.ID != id || g.Row.Mode != store.ModeOps || g.Row.OpsTarget != "aws" {
		t.Fatalf("GordonTaskByID = %d %+v, %v, %v; want %d ops aws", g.ID, g.Row, ok, err, id)
	}
}

// TestCreateOpsTask: a created ops task keeps its target, which the
// router's and the web app's reads both show.
func TestCreateOpsTask(t *testing.T) {
	s, _ := storetest.Open(t)
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "web-ops", Row: store.TaskRow{
		Project: "hollingsworth", Title: "rotate", Mode: store.ModeOps, OpsTarget: "ansible"}})
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := s.GordonTaskByID(ctx, id)
	if err != nil || g.Row.Mode != store.ModeOps || g.Row.OpsTarget != "ansible" {
		t.Fatalf("GordonTaskByID = %+v, %v; want ops ansible", g.Row, err)
	}
	v, err := s.TaskView(ctx, g.ID)
	if err != nil || v.Row.Mode != store.ModeOps || v.Row.OpsTarget != "ansible" {
		t.Fatalf("TaskView = %+v, %v; want ops ansible", v.Row, err)
	}
}

// TestOpsTargetMigration: the migration keeps every row without a
// target, and its check refuses a target on a task of another mode and
// a target that is none.
func TestOpsTargetMigration(t *testing.T) {
	_, conn, dbURL := migratedFromBefore(t, opsTargetMigration, func(dbURL string) {
		storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode, create_key)
			VALUES ('gordon', 'old', 'backlog', 'aws-apply', 'old')`)
	})
	var mode string
	var target *string
	if err := conn.QueryRow(ctx, `SELECT mode, ops_target FROM tasks WHERE create_key = 'old'`).
		Scan(&mode, &target); err != nil {
		t.Fatal(err)
	}
	if mode != "aws-apply" || target != nil {
		t.Errorf("old row: mode %q target %v, want aws-apply and none", mode, target)
	}
	for name, sql := range map[string]string{
		"target on a do task": `INSERT INTO tasks (project, title, status, mode, ops_target, create_key)
			VALUES ('gordon', 't', 'backlog', 'do', 'aws', 'a')`,
		"unknown target": `INSERT INTO tasks (project, title, status, mode, ops_target, create_key)
			VALUES ('gordon', 't', 'backlog', 'ops', 'prod', 'b')`,
	} {
		_, err := conn.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != checkViolation || pgErr.ConstraintName != "tasks_ops_target" {
			t.Errorf("%s: %v, want tasks_ops_target's check violation", name, err)
		}
	}
	storetest.Exec(t, dbURL, `INSERT INTO tasks (project, title, status, mode, ops_target, create_key)
		VALUES ('gordon', 't', 'backlog', 'ops', 'cluster', 'c')`)
}
