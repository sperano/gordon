package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// setAccountTarget is the task the set-account tests write.
const setAccountTarget = "task/12"

// setAccount runs SetAccount of task 12 for key, failing the test on an
// error.
func setAccount(t *testing.T, s *store.Store, key, account string) bool {
	t.Helper()
	superseded, err := s.SetAccount(ctx, setAccountTarget, key, 12, account)
	if err != nil {
		t.Fatalf("SetAccount(%s) = %v", key, err)
	}
	return superseded
}

// accountOf reads task taskID's row's account, failing the test on an
// error.
func accountOf(t *testing.T, s *store.Store, taskID int64) string {
	t.Helper()
	a, err := s.TaskAccount(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestSetAccount: the owner's account is written to the row, changed and
// cleared (NULL); the row's cores and memory stay; a task without a row
// has nothing written and reads none.
func TestSetAccount(t *testing.T) {
	s, dbURL := storetest.Open(t)
	setResourcesRow(t, s, "cores-2", "8Gi")
	key := seedAction(t, dbURL, action.SetAccount, setAccountTarget, "c1", store.ActionRunning, "")
	if setAccount(t, s, key, "primary") {
		t.Fatal("superseded, want written")
	}
	if got := accountOf(t, s, 12); got != "primary" {
		t.Errorf("account %q, want primary", got)
	}
	if got := resourcesOf(t, s, 12); got != (route.Resources{Cores: "cores-2", Memory: "8Gi", Account: "primary"}) {
		t.Errorf("resources %+v, want the choices and primary", got)
	}
	setAccount(t, s, key, "")
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE task_key = 12 AND account IS NULL AND cores = 'cores-2'`); n != 1 {
		t.Errorf("%d rows with account NULL and cores kept, want 1", n)
	}
	if _, err := s.SetAccount(ctx, "task/13", "k", 13, "primary"); err != nil {
		t.Errorf("SetAccount without a row = %v, want nothing written", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE task_key = 13`); n != 0 {
		t.Errorf("%d rows of task 13, want none", n)
	}
	if got := accountOf(t, s, 13); got != "" {
		t.Errorf("account without a row %q, want none", got)
	}
}

// TestSetAccountSuperseded: a set-account queued after this one, still
// to run or made, supersedes it (no row write); one dead-lettered, of
// another task or another kind does not.
func TestSetAccountSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name, state, lastError string
		kind                   action.Kind
		target                 string
		want                   bool
	}{
		{"pending", store.ActionPending, "", action.SetAccount, setAccountTarget, true},
		{"done", store.ActionDone, "", action.SetAccount, setAccountTarget, true},
		{"failed", store.ActionFailed, "boom", action.SetAccount, setAccountTarget, false},
		{"other task", store.ActionPending, "", action.SetAccount, "task/13", false},
		{"other kind", store.ActionPending, "", action.SetResources, setAccountTarget, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			setResourcesRow(t, s, "", "")
			key := seedAction(t, dbURL, action.SetAccount, setAccountTarget, "c1", store.ActionRunning, "")
			seedAction(t, dbURL, tc.kind, tc.target, "c2", tc.state, tc.lastError)
			if got := setAccount(t, s, key, "secondary"); got != tc.want {
				t.Errorf("superseded %v, want %v", got, tc.want)
			}
			want := map[bool]string{true: "", false: "secondary"}[tc.want]
			if got := accountOf(t, s, 12); got != want {
				t.Errorf("account %q, want %q", got, want)
			}
		})
	}
}

// TestTaskReadsCarryTheAccount: the linked-task read and the web role's
// task view read the row's account.
func TestTaskReadsCarryTheAccount(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `UPDATE tasks SET account = 'primary' WHERE task_key = 101`)
	linked, err := owner.LinkedTask(ctx, 101, "gordon")
	if err != nil || linked.Resources.Account != "primary" {
		t.Fatalf("LinkedTask = %+v, %v; want account primary", linked.Resources, err)
	}
	v, err := web.TaskView(ctx, gordonID(t, owner, 101))
	if err != nil || v.Row.Account != "primary" {
		t.Fatalf("TaskView account %q, %v; want primary", v.Row.Account, err)
	}
	if v, err := web.TaskView(ctx, gordonID(t, owner, 102)); err != nil || v.Row.Account != "" {
		t.Fatalf("TaskView of no account %q, %v; want none", v.Row.Account, err)
	}
}

// TestWebTaskRunsReadTheirAccount: the web role reads a run's account,
// generated from its recorded profile; a run of none reads "".
func TestWebTaskRunsReadTheirAccount(t *testing.T) {
	owner, web, dbURL := webStore(t)
	inbox, g := accept(t, owner, "k"), gordonID(t, owner, 101)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, phase, generation,
			created_at, updated_at) VALUES
		('grdn-a', 'task-implement', $1, jsonb_build_object('gordon_task_id', $2::bigint),
			'{"account":"primary","credential_secret":"claude-oauth-primary"}', 'active', '', 1,
			'2026-12-06T12:00:00Z', '2026-12-06T12:00:00Z'),
		('grdn-b', 'task-implement', $1, jsonb_build_object('gordon_task_id', $2::bigint),
			'{"credential_secret":"claude-oauth"}', 'active', '', 1, '2026-12-06T11:00:00Z', '2026-12-06T11:00:00Z')`,
		inbox, g)
	runs, err := web.TaskRuns(ctx, 101)
	if err != nil || len(runs) != 2 || runs[0].Name != "grdn-a" || runs[0].Account != "primary" ||
		runs[1].Name != "grdn-b" || runs[1].Account != "" {
		t.Fatalf("TaskRuns = %+v, %v; want grdn-a on primary, grdn-b on none", runs, err)
	}
}
