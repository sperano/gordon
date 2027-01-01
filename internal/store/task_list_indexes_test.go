package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const taskListIndexesMigration = "202612220104_task_list_indexes.sql"

// planTasks and planPRsPerTask size the tables the plans are read on:
// enough rows that a sequential scan and a sort cost more than the
// indexes.
const (
	planTasks      = 5000
	planPRsPerTask = 2
	// planTaskID is a task with pull requests whose reads are planned.
	planTaskID = 4242
	// planLimit is the board's per-lane limit.
	planLimit = 200
	// backlogEvery puts every backlogEvery-th task in the backlog, the
	// others done.
	backlogEvery = 10
)

// planNode is one node of EXPLAIN (FORMAT JSON)'s plan.
type planNode struct {
	NodeType  string     `json:"Node Type"`
	Relation  string     `json:"Relation Name"`
	IndexName string     `json:"Index Name"`
	Plans     []planNode `json:"Plans"`
}

// flatten is n and every node below it, depth first.
func (n planNode) flatten() []planNode {
	out := []planNode{n}
	for _, c := range n.Plans {
		out = append(out, c.flatten()...)
	}
	return out
}

// explain plans sql with args on the analyzed planTasks tasks.
func explain(t *testing.T, dbURL, sql string, args ...any) []planNode {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var raw []byte
	if err := conn.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plans []struct {
		Plan planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 {
		t.Fatalf("EXPLAIN = %s, want one plan", raw)
	}
	return plans[0].Plan.flatten()
}

// seedPlanTables fills tasks, most done as on a long-lived board, with
// planPRsPerTask pull requests each, and analyzes both.
func seedPlanTables(t *testing.T) string {
	t.Helper()
	_, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode, updated_at)
		OVERRIDING SYSTEM VALUE
		SELECT i, 'gordon', '', CASE WHEN i % $2::int = 0 THEN 'backlog' ELSE 'done' END, 'do',
			timestamptz '2026-12-01 00:00Z' + i * interval '1 minute'
		FROM generate_series(1, $1::int) i`, planTasks, backlogEvery)
	storetest.Exec(t, dbURL, `INSERT INTO task_pull_requests (repository, number, task_key)
		SELECT 'sperano/gordon', (i - 1) * $2::int + n, i
		FROM generate_series(1, $1::int) i, generate_series(1, $2::int) n`, planTasks, planPRsPerTask)
	storetest.Exec(t, dbURL, `ANALYZE tasks, task_pull_requests`)
	return dbURL
}

// readsIndex reports whether a node of plan scans index.
func readsIndex(plan []planNode, index string) bool {
	return slices.ContainsFunc(plan, func(n planNode) bool { return n.IndexName == index })
}

// scansSeq reports whether a node of plan reads relation sequentially.
func scansSeq(plan []planNode, relation string) bool {
	return slices.ContainsFunc(plan, func(n planNode) bool { return n.NodeType == "Seq Scan" && n.Relation == relation })
}

// TestTaskPullRequestReadsUseTheTaskIndex: a task's pull requests, alone
// or among others', are read from task_pull_requests_task, not by
// scanning the table.
func TestTaskPullRequestReadsUseTheTaskIndex(t *testing.T) {
	dbURL := seedPlanTables(t)
	for name, plan := range map[string][]planNode{
		"TaskPullRequests": explain(t, dbURL, store.TaskPullRequestsQuery, int64(planTaskID)),
		"PullRequestsOf":   explain(t, dbURL, store.PullRequestsOfQuery, []int64{planTaskID, planTaskID + 1}),
	} {
		if !readsIndex(plan, "task_pull_requests_task") || scansSeq(plan, "task_pull_requests") {
			t.Errorf("%s plan = %+v, want task_pull_requests read by task_pull_requests_task", name, plan)
		}
	}
}

// TestTasksPlanReadsLanesInIndexOrder: the inbox's read (PlanApproval),
// the board's (PlanApproval, SplitBlocked, LeaveKeptPlans and
// SplitPlanning) and the
// same read with neither take each status lane's first tasks from
// tasks_lane_order, without a window over every task of the lane.
func TestTasksPlanReadsLanesInIndexOrder(t *testing.T) {
	dbURL := seedPlanTables(t)
	statuses := []string{string(store.StatusBacklog), string(store.StatusDone)}
	for _, c := range []struct{ plans, board bool }{{false, false}, {true, false}, {true, true}} {
		plan := explain(t, dbURL, store.TasksQuery, statuses, "", planLimit, true, false, true, false, c.plans,
			c.board, c.board, c.board)
		if !readsIndex(plan, "tasks_lane_order") {
			t.Errorf("%+v: Tasks plan = %+v, want the lanes read by tasks_lane_order", c, plan)
		}
		if slices.ContainsFunc(plan, func(n planNode) bool { return n.NodeType == "WindowAgg" }) {
			t.Errorf("%+v: Tasks plan = %+v, want no window", c, plan)
		}
	}
}

// TestWebTasksLimitsEachLaneAndCountsAll: on the seeded tables each lane
// returns its planLimit most recently changed tasks, the highest ids,
// and counts every task of the lane.
func TestWebTasksLimitsEachLaneAndCountsAll(t *testing.T) {
	dbURL := seedPlanTables(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	views, totals, err := s.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog,
		store.StatusDone}, Limit: planLimit, SplitApproval: true})
	if err != nil {
		t.Fatal(err)
	}
	want := map[store.TaskLane]int{{Status: store.StatusBacklog}: planTasks / backlogEvery,
		{Status: store.StatusDone}: planTasks - planTasks/backlogEvery}
	if !reflect.DeepEqual(totals, want) {
		t.Errorf("totals = %v, want %v", totals, want)
	}
	got := make([]int64, len(views))
	for i, v := range views {
		got[i] = v.ID
	}
	if want := append(seededLane(true), seededLane(false)...); !reflect.DeepEqual(got, want) {
		t.Errorf("Tasks ids = %v, want %v", got, want)
	}
}

// seededLane is the ids seedPlanTables gives the backlog lane (backlog)
// or the done lane, highest first, cut to planLimit.
func seededLane(backlog bool) []int64 {
	var ids []int64
	for id := int64(planTasks); id > 0 && len(ids) < planLimit; id-- {
		if (id%backlogEvery == 0) == backlog {
			ids = append(ids, id)
		}
	}
	return ids
}

// TestTaskListIndexesLockTimeoutCanRetry: the migration gives up on a
// table a writer holds, and the next run builds both indexes.
func TestTaskListIndexesLockTimeoutCanRetry(t *testing.T) {
	const lockNotAvailable = "55P03"
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, taskListIndexesMigration); err != nil {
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
	if _, err := tx.Exec(ctx, `LOCK TABLE tasks IN ROW EXCLUSIVE MODE`); err != nil {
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
	for _, index := range []string{"task_pull_requests_task", "tasks_lane_order"} {
		var valid bool
		storetest.QueryRow(t, dbURL, `SELECT indisvalid FROM pg_index WHERE indexrelid = $1::regclass`,
			[]any{index}, &valid)
		if !valid {
			t.Errorf("index %s is invalid", index)
		}
	}
}
