package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskRow is a row of project gordon in status, with the fix-suggestions
// flag a new row takes when its project has no settings.
func taskRow(id int64, status store.TaskStatus) store.TaskRow {
	return store.TaskRow{VikunjaID: id, Key: id, Project: "gordon", Title: "T", Status: status, Mode: store.ModeDo,
		FixSuggestions: store.DefaultFixSuggestions}
}

// syncAs syncs row, then puts its task in row.Status as Gordon's
// decisions would (the sync keeps a stored row's status), and syncs it
// again, so the flags follow that status.
func syncAs(t *testing.T, s *store.Store, dbURL string, row store.TaskRow) {
	t.Helper()
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE vikunja_id = $1`, row.VikunjaID, string(row.Status))
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
}

// relations reads every stored relation by Vikunja id, ordered.
func relations(t *testing.T, dbURL string) []store.TaskRelation {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT a.vikunja_id, r.kind, b.vikunja_id FROM task_relations r
		JOIN tasks a ON a.id = r.task_id JOIN tasks b ON b.id = r.other_id
		ORDER BY a.vikunja_id, r.kind, b.vikunja_id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (store.TaskRelation, error) {
		var rel store.TaskRelation
		err := r.Scan(&rel.Task, &rel.Kind, &rel.Other)
		return rel, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// agentEffortNull reports whether a task row's agent and effort columns
// are NULL in the database (TaskByKey reads NULL as "").
func agentEffortNull(t *testing.T, dbURL string, vikunjaID int64) (agent, effort bool) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := conn.QueryRow(ctx, `SELECT agent IS NULL, effort IS NULL FROM tasks WHERE vikunja_id = $1`, vikunjaID).
		Scan(&agent, &effort); err != nil {
		t.Fatal(err)
	}
	return agent, effort
}

// TestSyncTasksUpserts: a new row is inserted with NULL agent and effort
// for empty ones (its project has no settings) and in the backlog for an
// empty status, the last row of a task wins, an unchanged row counts
// nothing, a changed one is rewritten but for its status, and an empty
// agent or effort keeps the row's, changed or not.
func TestSyncTasksUpserts(t *testing.T) {
	s, dbURL := storetest.Open(t)
	full := store.TaskRow{VikunjaID: 1, Key: 1, Project: "gordon", Title: "Full", Status: store.StatusRunning,
		Mode: store.ModeDiscuss, Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true,
		FixSuggestions: store.DefaultFixSuggestions}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(1, store.StatusBacklog), full, taskRow(2, store.StatusBacklog)}, nil); n != 2 || err != nil {
		t.Fatalf("SyncTasks = %d, %v; want the 2 tasks inserted", n, err)
	}
	if a, e := agentEffortNull(t, dbURL, 2); !a || !e {
		t.Fatalf("task 2 agent NULL %v, effort NULL %v; want both NULL", a, e)
	}
	if a, e := agentEffortNull(t, dbURL, 1); a || e {
		t.Fatalf("task 1 agent NULL %v, effort NULL %v; want both set", a, e)
	}
	if _, got, err := s.TaskByKey(ctx, 1); err != nil || got != full {
		t.Fatalf("task 1 = %+v, %v; want the last row %+v", got, err, full)
	}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{full, taskRow(2, store.StatusBacklog)}, nil); n != 0 || err != nil {
		t.Fatalf("unchanged SyncTasks = %d, %v; want 0", n, err)
	}
	unassigned := full
	unassigned.Agent, unassigned.Effort = "", ""
	if n, err := s.SyncTasks(ctx, []store.TaskRow{unassigned}, nil); n != 0 || err != nil {
		t.Fatalf("SyncTasks without agent nor effort = %d, %v; want 0: the row keeps its own", n, err)
	}
	changed := unassigned
	changed.Status, changed.Agent = store.StatusDone, "claude-fable"
	if n, err := s.SyncTasks(ctx, []store.TaskRow{changed}, nil); n != 1 || err != nil {
		t.Fatalf("changed SyncTasks = %d, %v; want 1", n, err)
	}
	want := changed
	want.Status, want.Effort = full.Status, full.Effort
	if _, got, err := s.TaskByKey(ctx, 1); err != nil || got != want {
		t.Fatalf("task 1 = %+v, %v; want %+v: the row keeps its status", got, err, want)
	}
	reopened := changed
	reopened.Status, reopened.Agent = store.StatusBacklog, ""
	if n, err := s.SyncTasks(ctx, []store.TaskRow{reopened}, nil); n != 0 || err != nil {
		t.Fatalf("SyncTasks of a status alone = %d, %v; want 0: Gordon's decisions own it", n, err)
	}
	if _, got, err := s.TaskByKey(ctx, 1); err != nil || got != want {
		t.Fatalf("task 1 = %+v, %v; want %+v: a changed row keeps its agent and status", got, err, want)
	}
	retitled := reopened
	retitled.Title, retitled.Effort = "renamed", ""
	if n, err := s.SyncTasks(ctx, []store.TaskRow{retitled}, nil); n != 1 || err != nil {
		t.Fatalf("retitled SyncTasks = %d, %v; want 1", n, err)
	}
	want.Title = "renamed"
	if _, got, err := s.TaskByKey(ctx, 1); err != nil || got != want {
		t.Fatalf("task 1 = %+v, %v; want %+v: a row changed with no agent nor effort keeps its own", got, err, want)
	}
	unset := taskRow(4, "")
	if _, err := s.SyncTasks(ctx, []store.TaskRow{unset}, nil); err != nil {
		t.Fatal(err)
	}
	if _, got, err := s.TaskByKey(ctx, 4); err != nil || got.Status != store.StatusBacklog {
		t.Fatalf("task 4 = %+v, %v; want a new row without a status in the backlog", got, err)
	}
	if _, _, err := s.TaskByKey(ctx, 3); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("missing task read = %v, want no rows", err)
	}
	if n, err := s.SyncTasks(ctx, nil, []store.TaskRelation{{Task: 1, Kind: store.RelationParent, Other: 2}}); n != 0 || err != nil {
		t.Fatalf("SyncTasks without rows = %d, %v", n, err)
	}
}

// TestSyncTasksInheritsProjectSettings: a task created once its project
// has settings takes the default agent and effort Vikunja does not give
// it and the project's fix-suggestions setting (off here), and keeps them
// when the settings change later; a task created before, or in a project
// without settings, inherits nothing (fix suggestions on).
func TestSyncTasksInheritsProjectSettings(t *testing.T) {
	s, dbURL := storetest.Open(t)
	before := taskRow(1, store.StatusBacklog)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{before}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeDiscuss, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	assigned := taskRow(3, store.StatusRunning)
	assigned.Agent = "claude-opus"
	elsewhere := taskRow(4, store.StatusBacklog)
	elsewhere.Project = "vigie"
	rows := []store.TaskRow{before, taskRow(2, store.StatusBacklog), assigned, elsewhere}
	if n, err := s.SyncTasks(ctx, rows, nil); n != 3 || err != nil {
		t.Fatalf("SyncTasks = %d, %v; want the 3 new tasks inserted", n, err)
	}
	if _, err := s.UpdateProjectSettings(ctx, store.ProjectSettings{Project: "gordon", DefaultAgent: "claude-opus",
		DefaultMode: store.ModeDo, DefaultEffort: "max", UpdatedBy: settingsEditor}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SyncTasks(ctx, rows, nil); n != 0 || err != nil {
		t.Fatalf("SyncTasks after a settings change = %d, %v; want 0", n, err)
	}
	inherited := taskRow(2, store.StatusBacklog)
	inherited.Agent, inherited.Effort, inherited.FixSuggestions = "claude-fable", "low", false
	assignedWant := assigned
	assignedWant.Effort, assignedWant.FixSuggestions = "low", false
	for _, want := range []store.TaskRow{before, inherited, assignedWant, elsewhere} {
		if _, got, err := s.TaskByKey(ctx, want.VikunjaID); err != nil || got != want {
			t.Errorf("task %d = %+v, %v; want %+v", want.VikunjaID, got, err, want)
		}
	}
	if a, e := agentEffortNull(t, dbURL, 1); !a || !e {
		t.Fatalf("task created before the settings: agent NULL %v, effort NULL %v; want both NULL", a, e)
	}
}

// TestSyncTasksKeepsTheOrigin: a new row takes its origin (NULL for
// none), a row synced with one gains it, and a later sync without one
// (its label removed) keeps it and changes nothing.
func TestSyncTasksKeepsTheOrigin(t *testing.T) {
	s, dbURL := storetest.Open(t)
	triaged, plain := taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog)
	triaged.Origin = store.OriginClusterTriage
	if _, err := s.SyncTasks(ctx, []store.TaskRow{triaged, plain}, nil); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 2 AND origin IS NULL`); n != 1 {
		t.Fatalf("task without an origin: %d rows with a NULL origin, want 1", n)
	}
	if _, got, err := s.TaskByKey(ctx, 1); err != nil || got != triaged {
		t.Fatalf("task 1 = %+v, %v; want %+v", got, err, triaged)
	}
	labelled := plain
	labelled.Origin = store.OriginClusterTriage
	if n, err := s.SyncTasks(ctx, []store.TaskRow{labelled}, nil); n != 1 || err != nil {
		t.Fatalf("SyncTasks with a new origin = %d, %v; want 1", n, err)
	}
	if n, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(1, store.StatusBacklog), plain}, nil); n != 0 || err != nil {
		t.Fatalf("SyncTasks without the origins = %d, %v; want 0: the rows keep theirs", n, err)
	}
	for _, want := range []store.TaskRow{triaged, labelled} {
		if _, got, err := s.TaskByKey(ctx, want.VikunjaID); err != nil || got != want {
			t.Fatalf("task %d = %+v, %v; want %+v", want.VikunjaID, got, err, want)
		}
	}
}

func TestSyncTasksRefusesBadFields(t *testing.T) {
	s, _ := storetest.Open(t)
	const checkViolation = "23514"
	badOrigin := taskRow(1, store.StatusBacklog)
	badOrigin.Origin = "renovate"
	for _, row := range []store.TaskRow{taskRow(1, "blocked"), {VikunjaID: 1, Project: "p", Status: store.StatusDone, Mode: "implement"},
		badOrigin} {
		_, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
			t.Errorf("SyncTasks(%+v) = %v, want a check violation", row, err)
		}
	}
}

// TestSyncTasksReplacesRelations: the relations given become the whole
// set touching the synced tasks: a relation that went is deleted, one
// naming a task without a row skipped, a related pair stored once, lower
// id first; relations not touching the synced tasks stay.
func TestSyncTasksReplacesRelations(t *testing.T) {
	s, dbURL := storetest.Open(t)
	all := []store.TaskRow{taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog),
		taskRow(3, store.StatusBacklog), taskRow(4, store.StatusBacklog), taskRow(5, store.StatusBacklog)}
	first := []store.TaskRelation{
		{Task: 1, Kind: store.RelationBlockedBy, Other: 3},
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if _, err := s.SyncTasks(ctx, all, first); err != nil {
		t.Fatal(err)
	}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, first) {
		t.Fatalf("relations %+v, want %+v", got, first)
	}
	second := []store.TaskRelation{
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 2, Kind: store.RelationRelated, Other: 1},
		{Task: 1, Kind: store.RelationRelated, Other: 2},
		{Task: 1, Kind: store.RelationBlockedBy, Other: 99},
		{Task: 1, Kind: store.RelationBlockedBy, Other: 1},
	}
	if _, err := s.SyncTasks(ctx, all[:2], second); err != nil {
		t.Fatal(err)
	}
	want := []store.TaskRelation{
		{Task: 1, Kind: store.RelationParent, Other: 2},
		{Task: 1, Kind: store.RelationRelated, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("relations %+v, want %+v", got, want)
	}
}

// TestSyncTasksRemovesRelationsThroughTheOtherTask: a relation stored on
// an unsynced task whose other task is synced is deleted when the synced
// task's relations lack it; the unsynced task's other relations stay.
func TestSyncTasksRemovesRelationsThroughTheOtherTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	all := []store.TaskRow{taskRow(2, store.StatusBacklog), taskRow(4, store.StatusBacklog), taskRow(5, store.StatusBacklog)}
	first := []store.TaskRelation{
		{Task: 4, Kind: store.RelationBlockedBy, Other: 2},
		{Task: 4, Kind: store.RelationBlockedBy, Other: 5},
	}
	if _, err := s.SyncTasks(ctx, all, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncTasks(ctx, all[:1], nil); err != nil {
		t.Fatal(err)
	}
	want := []store.TaskRelation{{Task: 4, Kind: store.RelationBlockedBy, Other: 5}}
	if got := relations(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("relations %+v, want %+v", got, want)
	}
}

// TestWithTaskSyncPass: fn runs under the lock; while another session
// holds it, fn does not run and the pass reports false; fn's error is
// returned.
func TestWithTaskSyncPass(t *testing.T) {
	s, dbURL := storetest.Open(t)
	boom := errors.New("boom")
	ran, err := s.WithTaskSyncPass(ctx, func(context.Context) error { return boom })
	if !ran || !errors.Is(err, boom) {
		t.Fatalf("WithTaskSyncPass = %v, %v; want ran with fn's error", ran, err)
	}
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", store.TaskPassLockKey); err != nil {
		t.Fatal(err)
	}
	called := false
	ran, err = s.WithTaskSyncPass(ctx, func(context.Context) error { called = true; return nil })
	if ran || err != nil || called {
		t.Fatalf("WithTaskSyncPass while held = %v, %v (fn called %v); want skipped", ran, err, called)
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", store.TaskPassLockKey); err != nil {
		t.Fatal(err)
	}
	ran, err = s.WithTaskSyncPass(ctx, func(context.Context) error { called = true; return nil })
	if !ran || err != nil || !called {
		t.Fatalf("WithTaskSyncPass after release = %v, %v (fn called %v); want ran", ran, err, called)
	}
}

func TestOpenAndCloseTasks(t *testing.T) {
	s, _ := storetest.Open(t)
	rows := []store.TaskRow{taskRow(3, store.StatusRunning), taskRow(1, store.StatusBacklog),
		taskRow(2, store.StatusDone), taskRow(4, store.StatusWontDo), taskRow(5, store.StatusWaitingOnYou)}
	if _, err := s.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OpenTasks(ctx); err != nil || !reflect.DeepEqual(got, []int64{1, 3, 5}) {
		t.Fatalf("OpenTasks = %v, %v; want [1 3 5]", got, err)
	}
	if n, err := s.CloseTasks(ctx, []int64{3, 4, 99}, store.StatusWontDo); n != 1 || err != nil {
		t.Fatalf("CloseTasks = %d, %v; want only task 3 changed", n, err)
	}
	if _, got, _ := s.TaskByKey(ctx, 3); got.Status != store.StatusWontDo {
		t.Fatalf("task 3 status %q, want wont_do", got.Status)
	}
	if n, err := s.CloseTasks(ctx, nil, store.StatusDone); n != 0 || err != nil {
		t.Fatalf("CloseTasks of nothing = %d, %v", n, err)
	}
	if _, err := s.CloseTasks(ctx, []int64{1}, store.StatusRunning); err == nil ||
		err.Error() != `close tasks: "running" is not a closed status` {
		t.Fatalf("CloseTasks to running = %v, want refused", err)
	}
	if got, err := s.OpenTasks(ctx); err != nil || !reflect.DeepEqual(got, []int64{1, 5}) {
		t.Fatalf("OpenTasks = %v, %v; want [1 5]", got, err)
	}
}

func TestTaskByID(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{VikunjaID: 2077, Key: 2077, Project: "gordon", Title: "M1.4", Status: store.StatusRunning, Mode: store.ModeDo,
		Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true, FixSuggestions: store.DefaultFixSuggestions,
		Origin: store.OriginClusterTriage}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.TaskByKey(ctx, 2077)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.TaskByID(ctx, id)
	if err != nil || !reflect.DeepEqual(got, row) {
		t.Fatalf("TaskByID = %+v, %v; want %+v", got, err, row)
	}
	if _, err := s.TaskByID(ctx, id+100); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unknown task: %v, want ErrNoTask", err)
	}
}

// TestTaskRelationsOf: each stored relation reads from both sides, with
// the kind as the read task sees it, ordered by kind then id.
func TestTaskRelationsOf(t *testing.T) {
	s, _ := storetest.Open(t)
	rows := []store.TaskRow{taskRow(10, store.StatusRunning), taskRow(11, store.StatusBacklog),
		taskRow(12, store.StatusDone), taskRow(13, store.StatusQueued), taskRow(14, store.StatusReview),
		taskRow(15, store.StatusBacklog), taskRow(16, store.StatusBacklog), taskRow(17, store.StatusBacklog)}
	rows[1].Agent, rows[1].Effort, rows[1].Local = "claude-opus", "high", true
	rows[3].ManualSteps = true
	rows[4].Origin = store.OriginClusterTriage
	rels := []store.TaskRelation{
		{Task: 10, Kind: store.RelationParent, Other: 11},    // 10's parent is 11
		{Task: 12, Kind: store.RelationParent, Other: 10},    // 12 is 10's subtask
		{Task: 10, Kind: store.RelationBlockedBy, Other: 13}, // 10 blocked by 13
		{Task: 14, Kind: store.RelationBlockedBy, Other: 10}, // 10 blocks 14
		// 17 comes from the first side of the query, 15 from the second
		// and, rewritten below, after 17 in the table: only the id
		// tie-break orders them.
		{Task: 10, Kind: store.RelationRelated, Other: 17},
		{Task: 15, Kind: store.RelationRelated, Other: 10},
		{Task: 15, Kind: store.RelationRelated, Other: 16}, // not 10's
	}
	if _, err := s.SyncTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	rows[5].Title = "renamed"
	if _, err := s.SyncTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]int64{}
	for _, r := range rows {
		id, _, err := s.TaskByKey(ctx, r.VikunjaID)
		if err != nil {
			t.Fatal(err)
		}
		ids[r.VikunjaID] = id
	}
	got, err := s.TaskRelationsOf(ctx, ids[10])
	if err != nil {
		t.Fatal(err)
	}
	want := []store.RelatedTask{
		{Kind: store.RelatedBlockedBy, ID: ids[13], Row: rows[3]},
		{Kind: store.RelatedBlocking, ID: ids[14], Row: rows[4]},
		{Kind: store.RelatedParent, ID: ids[11], Row: rows[1]},
		{Kind: store.RelatedRelated, ID: ids[15], Row: rows[5]},
		{Kind: store.RelatedRelated, ID: ids[17], Row: rows[7]},
		{Kind: store.RelatedSubtask, ID: ids[12], Row: rows[2]},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskRelationsOf = %+v\nwant %+v", got, want)
	}
	// The related side of a stored related pair reads it too.
	got, err = s.TaskRelationsOf(ctx, ids[16])
	if err != nil || !reflect.DeepEqual(got, []store.RelatedTask{{Kind: store.RelatedRelated, ID: ids[15], Row: rows[5]}}) {
		t.Fatalf("TaskRelationsOf(16) = %+v, %v", got, err)
	}
	if got, err := s.TaskRelationsOf(ctx, ids[16]+100); err != nil || len(got) != 0 {
		t.Fatalf("unknown task: %+v, %v; want none", got, err)
	}
}

// TestKeptMode: only an ask row Vikunja reads as do keeps its mode;
// every other pair takes Vikunja's.
func TestKeptMode(t *testing.T) {
	for _, c := range []struct{ row, vikunja, want store.TaskMode }{
		{store.ModeAsk, store.ModeDo, store.ModeAsk},
		{store.ModeAsk, store.ModeDiscuss, store.ModeDiscuss},
		{store.ModeAsk, store.ModeOps, store.ModeOps},
		{store.ModeDo, store.ModeAsk, store.ModeAsk},
		{store.ModeDo, store.ModeDiscuss, store.ModeDiscuss},
		{store.ModeDiscuss, store.ModeDo, store.ModeDo},
		{store.ModeDo, store.ModeDo, store.ModeDo},
	} {
		if got := store.KeptMode(c.row, c.vikunja); got != c.want {
			t.Errorf("KeptMode(%s, %s) = %s, want %s", c.row, c.vikunja, got, c.want)
		}
	}
}

// allModes is every task mode, for the row and Vikunja's side of a pair.
var allModes = []store.TaskMode{store.ModeAsk, store.ModeDo, store.ModeDiscuss, store.ModeOps,
	store.ModeAWSApply, store.ModeAnsibleApply}

// TestKeptModeSQLMirrorsKeptMode: for every pair of a row's mode and the
// mode Vikunja reads, the sync's SQL leaves the row in KeptMode's mode.
func TestKeptModeSQLMirrorsKeptMode(t *testing.T) {
	s, _ := storetest.Open(t)
	type pair struct{ row, vikunja store.TaskMode }
	var pairs []pair
	var rows []store.TaskRow
	for _, r := range allModes {
		for _, v := range allModes {
			id := int64(len(pairs) + 1)
			pairs = append(pairs, pair{r, v})
			rows = append(rows, store.TaskRow{VikunjaID: id, Project: "gordon", Title: "T", Mode: r})
		}
	}
	if _, err := s.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		rows[i].Mode = pairs[i].vikunja
	}
	if _, err := s.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	for i, p := range pairs {
		_, got, err := s.TaskByKey(ctx, rows[i].VikunjaID)
		if want := store.KeptMode(p.row, p.vikunja); err != nil || got.Mode != want {
			t.Errorf("row %s, Vikunja %s: mode %s, %v; want %s", p.row, p.vikunja, got.Mode, err, want)
		}
	}
}

// resyncPasses is how many times a test re-syncs tasks that already have
// a row before it syncs a new one.
const resyncPasses = 3

// TestSyncTasksSpendsNoIDOnExistingRows: re-syncing tasks that have a row
// draws no Gordon id, so a new task synced with them takes the id right
// after the last one issued.
func TestSyncTasksSpendsNoIDOnExistingRows(t *testing.T) {
	s, dbURL := storetest.Open(t)
	existing := []store.TaskRow{taskRow(1, store.StatusBacklog), taskRow(2, store.StatusBacklog)}
	for range resyncPasses + 1 {
		if _, err := s.SyncTasks(ctx, existing, nil); err != nil {
			t.Fatal(err)
		}
	}
	last := gordonIDOf(t, dbURL, 2)
	if _, err := s.SyncTasks(ctx, append(existing, taskRow(3, store.StatusBacklog)), nil); err != nil {
		t.Fatal(err)
	}
	if got, want := gordonIDOf(t, dbURL, 3), last+1; got != want {
		t.Fatalf("new task's Gordon id %d, want %d", got, want)
	}
}
