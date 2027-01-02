package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskRow is a row of project gordon in status, with the fix-suggestions
// flag a new row takes when its project has no settings.
func taskRow(id int64, status store.TaskStatus) store.TaskRow {
	return store.TaskRow{ID: id, Project: "gordon", Title: "T", Status: status, Mode: store.ModeDo,
		FixSuggestions: store.DefaultFixSuggestions}
}

// syncAs syncs row, then puts its task in row.Status as Gordon's
// decisions would (the sync keeps a stored row's status), and syncs it
// again, so the flags follow that status.
func syncAs(t *testing.T, s *store.Store, dbURL string, row store.TaskRow) {
	t.Helper()
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, row.ID, string(row.Status))
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
}

// relations reads every stored relation by Gordon id, ordered.
func relations(t *testing.T, dbURL string) []store.TaskRelation {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT a.id, r.kind, b.id FROM task_relations r
		JOIN tasks a ON a.id = r.task_id JOIN tasks b ON b.id = r.other_id
		ORDER BY a.id, r.kind, b.id`)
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
func agentEffortNull(t *testing.T, dbURL string, taskID int64) (agent, effort bool) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := conn.QueryRow(ctx, `SELECT agent IS NULL, effort IS NULL FROM tasks WHERE id = $1`, taskID).
		Scan(&agent, &effort); err != nil {
		t.Fatal(err)
	}
	return agent, effort
}

func TestTaskByID(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{ID: 2077, Project: "gordon", Title: "M1.4", Status: store.StatusRunning, Mode: store.ModeDo,
		Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true, FixSuggestions: store.DefaultFixSuggestions,
		Origin: store.OriginClusterTriage}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.TaskByID(ctx, 2077)
	if err != nil || !reflect.DeepEqual(got, row) {
		t.Fatalf("TaskByID = %+v, %v; want %+v", got, err, row)
	}
	if _, err := s.TaskByID(ctx, 2077+100); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unknown task: %v, want ErrNoTask", err)
	}
}

// TestTaskCreateKey: a created task reads its create key, a seeded one
// none, and an unknown id is ErrNoTask.
func TestTaskCreateKey(t *testing.T) {
	s, _ := storetest.Open(t)
	const key = "task:3/mcp-create_task-7-r1"
	id, _, err := s.CreateGordonTask(ctx, store.NewGordonTask{CreateKey: key,
		Row: store.TaskRow{Project: "gordon", Title: "Filed"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskCreateKey(ctx, id); err != nil || got != key {
		t.Fatalf("created = %q, %v; want %q", got, err, key)
	}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{taskRow(2078, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskCreateKey(ctx, 2078); err != nil || got != "" {
		t.Fatalf("seeded = %q, %v; want none", got, err)
	}
	if _, err := s.TaskCreateKey(ctx, id+1000); !errors.Is(err, store.ErrNoTask) {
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
	if _, err := s.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	rows[5].Title = "renamed"
	if _, err := s.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]int64{}
	for _, r := range rows {
		ids[r.ID] = r.ID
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

// allModes is every task mode, for the row and the seed's side of a pair.
var allModes = []store.TaskMode{store.ModeAsk, store.ModeDo, store.ModeOps,
	store.ModeAWSApply, store.ModeAnsibleApply}

// resyncPasses is how many times a test re-syncs tasks that already have
// a row before it syncs a new one.
const resyncPasses = 3

// TestTaskRowClosed: a done or won't-do task is closed; a task in any
// other status is not.
func TestTaskRowClosed(t *testing.T) {
	for status, want := range map[store.TaskStatus]bool{
		store.StatusBacklog: false, store.StatusQueued: false, store.StatusRunning: false, store.StatusWaitingOnYou: false,
		store.StatusReview: false, store.StatusReadyToMerge: false, store.StatusDone: true, store.StatusWontDo: true,
	} {
		if got := (store.TaskRow{Status: status}).Closed(); got != want {
			t.Errorf("TaskRow{Status: %s}.Closed() = %v, want %v", status, got, want)
		}
	}
}

// TestTaskRowStarted: a running, in-review, ready-to-merge or
// waiting-on-the-owner task is started; a task not started yet (backlog,
// queued) or closed is not.
func TestTaskRowStarted(t *testing.T) {
	for status, want := range map[store.TaskStatus]bool{
		store.StatusBacklog: false, store.StatusQueued: false, store.StatusRunning: true, store.StatusWaitingOnYou: true,
		store.StatusReview: true, store.StatusReadyToMerge: true, store.StatusDone: false, store.StatusWontDo: false,
	} {
		if got := (store.TaskRow{Status: status}).Started(); got != want {
			t.Errorf("TaskRow{Status: %s}.Started() = %v, want %v", status, got, want)
		}
	}
}
