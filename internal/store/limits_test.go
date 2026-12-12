package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// completionCredentialsVersion is the migration that adds
// run_completions.credential.
const completionCredentialsVersion = 10

var limitBase = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// completion inserts a run_completions row of inbox row id.
func completion(t *testing.T, dbURL string, id int64, name, credential, phase string, at time.Time, results string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase, completed_at, results, credential)
		VALUES ($1, $2, 'pr-review', $3, $4, $5::jsonb, $6)`, name, id, phase, at, results, credential)
}

func TestRecordCompletionRecordsTheRunsCredential(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := failedRun(t, s)
	storetest.Exec(t, dbURL, `UPDATE runs SET profile = profile || '{"credential_secret": "claude-oauth"}'`)
	for _, name := range []string{runName, "gone"} {
		if err := s.RecordCompletion(ctx, store.Completion{Name: name, InboxID: id, Family: run.TaskFollowUp,
			Phase: kelos.PhaseFailed}); err != nil {
			t.Fatal(err)
		}
	}
	var mine, gone string
	storetest.QueryRow(t, dbURL, `SELECT credential FROM run_completions WHERE name = $1`, []any{runName}, &mine)
	storetest.QueryRow(t, dbURL, `SELECT credential FROM run_completions WHERE name = 'gone'`, nil, &gone)
	if mine != "claude-oauth" || gone != "" {
		t.Errorf("credentials %q and %q, want claude-oauth for the run's and none for a run not stored", mine, gone)
	}
}

func TestAccountActivitySince(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := accept(t, s, "k")
	h := func(n int) time.Time { return limitBase.Add(time.Duration(n) * time.Hour) }
	weekly := `{"limit-type": "weekly", "limit-resets-at": "1765400000", "cost-usd": "1"}`
	completion(t, dbURL, id, "a1", "claude-oauth", kelos.PhaseFailed, h(1), weekly)
	completion(t, dbURL, id, "a2", "claude-oauth", kelos.PhaseFailed, h(3), `{"limit-type": "weekly", "limit-resets-at": "1765500000"}`)
	completion(t, dbURL, id, "a3", "claude-oauth", kelos.PhaseFailed, h(2), `{"limit-type": "five_hour"}`)
	completion(t, dbURL, id, "a4", "claude-oauth", kelos.PhaseFailed, h(4), `{"limit-resets-at": "1765600000"}`)
	completion(t, dbURL, id, "a5", "claude-oauth", kelos.PhaseFailed, h(5), `{"cost-usd": "2"}`)
	completion(t, dbURL, id, "a6", "claude-oauth", kelos.PhaseSucceeded, h(1), `{}`)
	completion(t, dbURL, id, "a7", "claude-oauth", kelos.PhaseSucceeded, h(2), `{}`)
	// Before since, with no credential, or a success reporting a limit: no stop.
	completion(t, dbURL, id, "b1", "codex-oauth", kelos.PhaseFailed, h(-1), weekly)
	completion(t, dbURL, id, "b2", "", kelos.PhaseFailed, h(1), weekly)
	completion(t, dbURL, id, "b3", "claude-oauth", kelos.PhaseSucceeded, h(7),
		`{"limit-type": "weekly", "limit-resets-at": "1765700000"}`)
	// No completion time: counted at its recording, unless that is before since.
	noTime := func(name, credential, phase string, recorded time.Time) {
		storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase, results, credential, recorded_at)
			VALUES ($1, $2, 'pr-review', $3, $4::jsonb, $5, $6)`, name, id, phase, weekly, credential, recorded)
	}
	noTime("c2", "codex-oauth", kelos.PhaseFailed, h(5))
	noTime("b4", "codex-oauth", kelos.PhaseFailed, h(-2))
	noTime("c3", "codex-oauth", kelos.PhaseSucceeded, h(9))
	noTime("b5", "gemini-oauth", kelos.PhaseSucceeded, h(-2))
	completion(t, dbURL, id, "c1", "codex-oauth", kelos.PhaseSucceeded, h(6), `{}`)
	got, err := s.AccountActivitySince(ctx, limitBase)
	if err != nil {
		t.Fatal(err)
	}
	success, codexSuccess := h(7), h(9)
	want := []store.AccountActivity{
		{Credential: "claude-oauth", LastSuccess: &success, Stops: []store.LimitStop{
			{ResetsAt: "1765600000", At: h(4)},
			{Type: "weekly", ResetsAt: "1765500000", At: h(3)},
			{Type: "five_hour", At: h(2)},
		}},
		{Credential: "codex-oauth", LastSuccess: &codexSuccess, Stops: []store.LimitStop{
			{Type: "weekly", ResetsAt: "1765400000", At: h(5)},
		}},
	}
	if !reflect.DeepEqual(normalize(got), want) {
		t.Errorf("AccountActivitySince = %+v, want %+v", got, want)
	}
}

// normalize puts the read times in UTC, as the expectations are.
func normalize(acts []store.AccountActivity) []store.AccountActivity {
	for i := range acts {
		if acts[i].LastSuccess != nil {
			u := acts[i].LastSuccess.UTC()
			acts[i].LastSuccess = &u
		}
		for j := range acts[i].Stops {
			acts[i].Stops[j].At = acts[i].Stops[j].At.UTC()
		}
	}
	return acts
}

// TestGrantWebReadsAccountActivity: the web role reads the accounts'
// activity; of a completion, never its family or project, nor a run's
// profile.
func TestGrantWebReadsAccountActivity(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	web := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Web: web}); err != nil {
		t.Fatal(err)
	}
	completion(t, dbURL, accept(t, owner, "k"), "a1", "codex-oauth", kelos.PhaseFailed, limitBase, `{"limit-type": "weekly"}`)
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	got, err := ws.AccountActivitySince(ctx, limitBase)
	if err != nil || len(got) != 1 || got[0].Credential != "codex-oauth" || len(got[0].Stops) != 1 {
		t.Fatalf("web AccountActivitySince = %+v, %v", got, err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{`SELECT family FROM run_completions`, `SELECT project FROM run_completions`,
		`SELECT profile FROM runs`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

// TestMigrateBackfillsCompletionCredentials: a completion recorded
// before the column gets its run's credential Secret; one whose run is
// gone or names none keeps none.
func TestMigrateBackfillsCompletionCredentials(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateTo(ctx, completionCredentialsVersion-1); err != nil {
		t.Fatal(err)
	}
	id := accept(t, s, "k")
	for name, profile := range map[string]string{"claude": `{"credential_secret": "claude-oauth"}`, "local": `{}`} {
		storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile)
			VALUES ($1, 'pr-review', $2, '{}', $3::jsonb)`, name, id, profile)
	}
	for _, name := range []string{"claude", "local", "gone"} {
		storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase)
			VALUES ($1, $2, 'pr-review', 'Failed')`, name, id)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"claude": "claude-oauth", "local": "", "gone": ""} {
		var got string
		storetest.QueryRow(t, dbURL, `SELECT credential FROM run_completions WHERE name = $1`, []any{name}, &got)
		if got != want {
			t.Errorf("%s's credential %q, want %q", name, got, want)
		}
	}
}
