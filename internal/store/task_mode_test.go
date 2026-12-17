package store_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// opsTargetMigration is the migration adding tasks.ops_target.
const opsTargetMigration = "202612170634_task_ops_target.sql"

// modeOf reads task key's mode and ops target, failing the test on an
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
	g, ok, err := s.GordonTaskByKey(ctx, id)
	if err != nil || !ok || g.Row.Mode != store.ModeOps || g.Row.OpsTarget != "aws" {
		t.Fatalf("GordonTaskByKey = %+v, %v, %v; want ops aws", g.Row, ok, err)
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

// TestCreateOpsTask: a created ops task keeps its target, which the
// router's and the web app's reads both show.
func TestCreateOpsTask(t *testing.T) {
	s, _ := storetest.Open(t)
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: "web-ops", Row: store.TaskRow{
		Project: "hollingsworth", Title: "rotate", Mode: store.ModeOps, OpsTarget: "ansible"}})
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := s.GordonTaskByKey(ctx, id)
	if err != nil || g.Row.Mode != store.ModeOps || g.Row.OpsTarget != "ansible" {
		t.Fatalf("GordonTaskByKey = %+v, %v; want ops ansible", g.Row, err)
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

// legacyModes are the retired label modes of values-hollingsworth.yaml,
// each covering hollingsworth.
var legacyModes = []store.LegacyOpsLabel{
	{Label: "ops", Owner: "eric", Target: "cluster", Projects: []string{"hollingsworth"}},
	{Label: "aws-apply", Owner: "eric", Target: "aws", Projects: []string{"hollingsworth"}},
	{Label: "ansible-apply", Owner: "eric", Target: "ansible", Projects: []string{"hollingsworth"}},
}

// labelled inserts a task of project in mode, created by creator,
// carrying labels, and returns its task key.
func labelled(t *testing.T, dbURL, title, project, mode, creator string, labels ...string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode, created_by, create_key)
		VALUES ($1, $2, 'backlog', $3, nullif($4, ''), $2) RETURNING id`, []any{project, title, mode, creator}, &id)
	for _, l := range labels {
		storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, $2, 'eric')`, id, l)
	}
	var key int64
	storetest.QueryRow(t, dbURL, `SELECT task_key FROM tasks WHERE id = $1`, []any{id}, &key)
	return key
}

// TestMoveLabelledOpsTasks: each task the retired labels routed to a
// label mode moves to ops with that mode's target and loses the label;
// a task the labels did not route (another creator, an uncovered
// project, two modes' labels, an ask task) keeps its
// mode and labels, but a row of a retired mode becomes do. A second call
// moves nothing, so the owner's later set-mode stands.
func TestMoveLabelledOpsTasks(t *testing.T) {
	s, dbURL := storetest.Open(t)
	type want struct {
		mode   store.TaskMode
		target string
		labels int
	}
	cases := map[string]struct {
		key  int64
		want want
	}{
		"ops":               {labelled(t, dbURL, "ops", "hollingsworth", "do", "eric", "ops", "local"), want{store.ModeOps, "cluster", 1}},
		"aws, legacy mode":  {labelled(t, dbURL, "aws", "hollingsworth", "aws-apply", "eric", "aws-apply"), want{store.ModeOps, "aws", 0}},
		"ansible":           {labelled(t, dbURL, "ansible", "hollingsworth", "ops", "eric", "ansible-apply"), want{store.ModeOps, "ansible", 0}},
		"another creator":   {labelled(t, dbURL, "agent", "hollingsworth", "do", "claude-opus", "ops"), want{store.ModeDo, "", 1}},
		"no creator":        {labelled(t, dbURL, "gordon", "hollingsworth", "do", "", "ops"), want{store.ModeDo, "", 1}},
		"uncovered project": {labelled(t, dbURL, "vigie", "vigie", "do", "eric", "ops"), want{store.ModeDo, "", 1}},
		"two modes":         {labelled(t, dbURL, "two", "hollingsworth", "ops", "eric", "ops", "aws-apply"), want{store.ModeDo, "", 2}},
		"discuss label":     {labelled(t, dbURL, "plan", "hollingsworth", "do", "eric", "ops", "discuss"), want{store.ModeOps, "cluster", 1}},
		"ask":               {labelled(t, dbURL, "ask", "hollingsworth", "ask", "eric", "ops"), want{store.ModeAsk, "", 1}},
		"legacy, no label":  {labelled(t, dbURL, "bare", "hollingsworth", "ansible-apply", "eric"), want{store.ModeDo, "", 0}},
	}
	moved, err := s.MoveLabelledOpsTasks(ctx, legacyModes)
	if err != nil {
		t.Fatal(err)
	}
	// The removed discuss mode's label is inert: the task carrying it with
	// the ops label moves too.
	if moved != 4 {
		t.Errorf("moved %d tasks, want 4", moved)
	}
	for name, c := range cases {
		mode, target := modeOf(t, s, c.key)
		labels := count(t, dbURL, `SELECT count(*) FROM task_labels l JOIN tasks t ON t.id = l.task_id
			WHERE t.task_key = $1`, c.key)
		if got := (want{mode, target, labels}); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
	ops := cases["ops"].key
	if _, err := s.SetTaskMode(ctx, string(action.Task(ops)), "k", ops, store.ModeDo, ""); err != nil {
		t.Fatal(err)
	}
	if moved, err := s.MoveLabelledOpsTasks(ctx, legacyModes); err != nil || moved != 0 {
		t.Fatalf("second move = %d, %v; want none", moved, err)
	}
	if mode, _ := modeOf(t, s, ops); mode != store.ModeDo {
		t.Errorf("the owner's set-mode undone: %q", mode)
	}
}

// TestMoveLabelledOpsTasksWithoutLabels: with no label configured,
// nothing moves to ops, but a row of a retired mode still becomes do.
func TestMoveLabelledOpsTasksWithoutLabels(t *testing.T) {
	s, dbURL := storetest.Open(t)
	key := labelled(t, dbURL, "aws", "hollingsworth", "aws-apply", "eric", "aws-apply")
	moved, err := s.MoveLabelledOpsTasks(ctx, []store.LegacyOpsLabel{{Target: "aws", Projects: []string{"hollingsworth"}}})
	if err != nil || moved != 0 {
		t.Fatalf("move = %d, %v; want none", moved, err)
	}
	if mode, target := modeOf(t, s, key); mode != store.ModeDo || target != "" {
		t.Errorf("mode %q target %q, want do", mode, target)
	}
}

// TestMoveLabelledOpsTasksKeepsATargetedTask: a task that already has an
// ops target keeps it and its label, even when that label is another
// target's.
func TestMoveLabelledOpsTasksKeepsATargetedTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	key := labelled(t, dbURL, "aws", "hollingsworth", "ops", "eric", "ops")
	storetest.Exec(t, dbURL, `UPDATE tasks SET ops_target = 'aws' WHERE task_key = $1`, key)
	if moved, err := s.MoveLabelledOpsTasks(ctx, legacyModes); err != nil || moved != 0 {
		t.Fatalf("move = %d, %v; want none", moved, err)
	}
	if mode, target := modeOf(t, s, key); mode != store.ModeOps || target != "aws" {
		t.Errorf("mode %q target %q, want ops aws", mode, target)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_labels l JOIN tasks t ON t.id = l.task_id
		WHERE t.task_key = $1 AND l.title = 'ops'`, key); n != 1 {
		t.Errorf("%d ops labels, want the label kept", n)
	}
}

// TestMoveLabelledOpsTasksWithoutOwner: a label mode without an owner
// routed no task, so its labelled task keeps its mode and label.
func TestMoveLabelledOpsTasksWithoutOwner(t *testing.T) {
	s, dbURL := storetest.Open(t)
	key := labelled(t, dbURL, "ops", "hollingsworth", "do", "eric", "ops")
	modes := []store.LegacyOpsLabel{{Label: "ops", Target: "cluster", Projects: []string{"hollingsworth"}}}
	if moved, err := s.MoveLabelledOpsTasks(ctx, modes); err != nil || moved != 0 {
		t.Fatalf("move = %d, %v; want none", moved, err)
	}
	if mode, target := modeOf(t, s, key); mode != store.ModeDo || target != "" {
		t.Errorf("mode %q target %q, want do", mode, target)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_labels l JOIN tasks t ON t.id = l.task_id
		WHERE t.task_key = $1`, key); n != 1 {
		t.Errorf("%d labels, want the label kept", n)
	}
}

// TestMoveLabelledOpsTasksYieldsToSetMode: an owner's set-mode that
// commits after the move read a labelled task, while the move waits for
// the row, wins when it changes the mode or the ops target: the move
// skips the task and leaves its label.
func TestMoveLabelledOpsTasksYieldsToSetMode(t *testing.T) {
	cases := map[string]struct {
		update string
		mode   store.TaskMode
		target string
	}{
		"mode and target": {`UPDATE tasks SET mode = 'ops', ops_target = 'aws' WHERE task_key = $1`, store.ModeOps, "aws"},
		"mode only":       {`UPDATE tasks SET mode = 'ask' WHERE task_key = $1`, store.ModeAsk, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			key := labelled(t, dbURL, "ops", "hollingsworth", "do", "eric", "ops")
			moved, err := moveWhileUpdating(t, s, dbURL, c.update, key)
			if err != nil || moved != 0 {
				t.Fatalf("move = %d, %v; want none", moved, err)
			}
			if mode, target := modeOf(t, s, key); mode != c.mode || target != c.target {
				t.Errorf("mode %q target %q, want the set-mode's %q %q", mode, target, c.mode, c.target)
			}
			if n := count(t, dbURL, `SELECT count(*) FROM task_labels l JOIN tasks t ON t.id = l.task_id
				WHERE t.task_key = $1`, key); n != 1 {
				t.Errorf("%d labels, want the label kept", n)
			}
		})
	}
}

// moveWhileUpdating runs MoveLabelledOpsTasks while another transaction
// holds task key's row, applies update (taking key as $1) once the move
// waits for that row, commits it and returns the move's result.
func moveWhileUpdating(t *testing.T, s *store.Store, dbURL, update string, key int64) (int, error) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE task_key = $1 FOR UPDATE`, key); err != nil {
		t.Fatal(err)
	}
	type result struct {
		moved int
		err   error
	}
	done := make(chan result, 1)
	go func() {
		moved, err := s.MoveLabelledOpsTasks(ctx, legacyModes)
		done <- result{moved, err}
	}()
	waitForLockWait(t, dbURL)
	if _, err := tx.Exec(ctx, update, key); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	return r.moved, r.err
}

// TestSeededRowTakesItsOpsTarget: a row a status change or a run seeds
// takes its seed mode's target: ops and the target for a target's run
// mode, do and none for the implementation run.
func TestSeededRowTakesItsOpsTarget(t *testing.T) {
	s, _ := storetest.Open(t)
	accept(t, s, "k1")
	seeded := ignored()
	seeded.StatusChange = &route.StatusChange{TaskID: 5, Status: route.StatusRunning,
		Seed: &route.TaskSeed{Project: "hollingsworth", Title: "Apply", Mode: profile.ModeAWSApply}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, seeded); err != nil {
		t.Fatal(err)
	}
	led := s.Ledger(ctx)
	for _, seed := range []struct {
		key  int64
		mode profile.Mode
	}{{6, profile.ModeAnsibleApply}, {7, profile.ModeImplement}} {
		if led.RunTask(seed.key, route.TaskSeed{Project: "hollingsworth", Title: "Run", Mode: seed.mode}) == 0 ||
			led.Err != nil {
			t.Fatalf("RunTask(%d): %v", seed.key, led.Err)
		}
	}
	for key, want := range map[int64]modeRow{5: {store.ModeOps, "aws"}, 6: {store.ModeOps, "ansible"},
		7: {store.ModeDo, ""}} {
		if mode, target := modeOf(t, s, key); (modeRow{mode, target}) != want {
			t.Errorf("task %d: mode %q target %q, want %+v", key, mode, target, want)
		}
	}
}

// modeRow is a task row's mode and ops target.
type modeRow struct {
	mode   store.TaskMode
	target string
}
