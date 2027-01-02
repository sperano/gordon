package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// reviewUID is the Task UID of the review run the run end tests record.
const reviewUID = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

// TestWebTaskRunsReadPullRequestRunsAndTheirEnd: a task's runs include
// the runs on its pull requests (named by its Gordon id, no task_id),
// not another task's; each finished generation answers its completion
// with its last attempt's exit (the attempt that finished last), an
// older generation's completion is not the current one's (neither the
// first nor the last attempt id), and a run with no completion has no end.
func TestWebTaskRunsReadPullRequestRunsAndTheirEnd(t *testing.T) {
	owner, web, dbURL := webStore(t)
	inbox, older := accept(t, owner, "k"), accept(t, owner, "k-older")
	g101, g102 := gordonID(t, owner, 101), gordonID(t, owner, 102)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state, phase, generation,
			created_at, updated_at) VALUES
		('grdn-r1', 'pr-review', 'gordon', $1, jsonb_build_object('gordon_task_id', $2::bigint, 'head_sha', 'abc'), '{}',
			'finished', 'Succeeded', 1, '2026-12-06T10:00:00Z', '2026-12-06T11:00:00Z'),
		('grdn-r2', 'pr-review', 'gordon', $1, jsonb_build_object('gordon_task_id', $3::bigint), '{}', 'active', '', 1,
			'2026-12-06T12:00:00Z', '2026-12-06T12:00:00Z'),
		('vik-101-impl', 'vikunja-impl', 'wiki', $1, jsonb_build_object('task_id', 101, 'gordon_task_id', $2::bigint), '{}',
			'finished', 'Failed', 2, '2026-12-06T09:00:00Z', '2026-12-06T09:30:00Z')`, inbox, g101, g102)
	storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase, task_uid, message, response,
			started_at, completed_at, head_sha) VALUES
		('grdn-r1', $1, 'pr-review', 'Succeeded', $3, 'done', 'verified 0 of 4 batches', '2026-12-06T10:00:00Z',
			'2026-12-06T10:30:00Z', 'abc'),
		('vik-101-impl', $2, 'vikunja-impl', 'Succeeded', '', '', '', NULL, NULL, '')`, inbox, older, reviewUID)
	storetest.Exec(t, dbURL, `INSERT INTO run_streams (task_uid, run_name, task_key) VALUES ($1, 'grdn-r1', 101)`,
		reviewUID)
	storetest.Exec(t, dbURL, `INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES
		($1, 'a', '{"container":{"exitCode":2,"reason":"OOMKilled","finishedAt":"2026-12-06T10:05:00Z"}}'),
		($1, 'b', '{"container":{"exitCode":1,"reason":"Error","finishedAt":"2026-12-06T10:29:00Z"}}'),
		($1, 'c', '{"container":{"exitCode":0,"reason":"Completed","finishedAt":"2026-12-06T10:10:00Z"}}')`, reviewUID)
	runs, err := web.TaskRuns(ctx, 101)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].Name != "grdn-r1" || runs[1].Name != "vik-101-impl" || runs[1].End != nil {
		t.Fatalf("TaskRuns = %+v, want the review run then the impl run, which has no current end", runs)
	}
	if runs[0].Project != "gordon" || runs[1].Project != "wiki" {
		t.Errorf("projects %q, %q; want each run's own, gordon and wiki", runs[0].Project, runs[1].Project)
	}
	e := runs[0].End
	if e == nil || e.Phase != kelos.PhaseSucceeded || e.Message != "done" || e.Response != "verified 0 of 4 batches" ||
		e.HeadSHA != "abc" || e.ExitCode == nil || *e.ExitCode != 1 || e.Reason != "Error" {
		t.Fatalf("end %+v, want the completion with the last attempt's exit 1 (Error)", e)
	}
	if d, ok := e.Duration(); !ok || d != 30*time.Minute {
		t.Errorf("duration %v, %v; want 30m", d, ok)
	}
}

// TestWebTaskRunsOfAGordonOnlyTask: a task only Gordon holds is read by
// its key, its Gordon id; a finished run whose stream holds no attempt
// has an end with no exit, and no duration without its start.
func TestWebTaskRunsOfAGordonOnlyTask(t *testing.T) {
	owner, web, dbURL := webStore(t)
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, status, mode) VALUES ('gordon', 'T', 'review', 'do')
		RETURNING id`, nil, &id)
	inbox := accept(t, owner, "k")
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, phase, generation)
		VALUES ('grdn-r', 'pr-review', $1, jsonb_build_object('gordon_task_id', $2::bigint), '{}', 'finished',
			'Failed', 1)`, inbox, id)
	storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase, task_uid, completed_at)
		VALUES ('grdn-r', $1, 'pr-review', 'Failed', $2, '2026-12-06T10:30:00Z')`, inbox, reviewUID)
	runs, err := web.TaskRuns(ctx, id)
	if err != nil || len(runs) != 1 || runs[0].Name != "grdn-r" {
		t.Fatalf("TaskRuns = %+v, %v; want the review run", runs, err)
	}
	e := runs[0].End
	if e == nil || e.Phase != kelos.PhaseFailed || e.ExitCode != nil || e.Reason != "" || e.Started != nil {
		t.Fatalf("end %+v, want Failed with no exit, reason or start", e)
	}
	if d, ok := e.Duration(); ok || d != 0 {
		t.Errorf("duration %v, %v; want unknown without the start", d, ok)
	}
}

// TestRunEndDurationNeedsBothTimes: a duration is known only with the
// start and the completion.
func TestRunEndDurationNeedsBothTimes(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, e := range []store.RunEnd{{Started: &at}, {Completed: &at}, {}} {
		if d, ok := e.Duration(); ok || d != 0 {
			t.Errorf("Duration of %+v = %v, %v; want unknown", e, d, ok)
		}
	}
}

// TestClaimRunStreamsOfPullRequestRuns: a run with no task_id is
// followed under its Gordon id's Gordon id; one whose Gordon id names no
// task is not followed.
func TestClaimRunStreamsOfPullRequestRuns(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES (77, 'gordon', 'T', 'review', 'do') RETURNING id`, nil, &id)
	storetest.Exec(t, dbURL, `UPDATE runs SET task_uid = $1, state = 'active', task_exists = true,
		identity = (identity - 'task_id') || jsonb_build_object('gordon_task_id', $2::bigint)`, streamUID, id+1)
	noStream(t, s, "of a run whose Gordon id names no task")
	storetest.Exec(t, dbURL, `UPDATE runs SET identity = identity || jsonb_build_object('gordon_task_id', $1::bigint)`,
		id)
	got := claimStream(t, s)
	if got.TaskID != 77 || got.RunName != runName {
		t.Fatalf("claimed %+v, want the run under task key 77", got)
	}
}

// TestRecordCompletionKeepsTheEnd: the end's message, start and the
// run's head are recorded; the answer is kept to its last
// MaxCompletionResponse bytes, cut on a rune boundary.
func TestRecordCompletionKeepsTheEnd(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := failedRun(t, s)
	storetest.Exec(t, dbURL, `UPDATE runs SET identity = identity || '{"head_sha": "abc"}'`)
	started := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	tail := strings.Repeat("x", store.MaxCompletionResponse-1)
	// "é" is two bytes: the cut falls on its second, which is dropped.
	answer := "ab" + "é" + tail
	if err := s.RecordCompletion(ctx, store.Completion{Name: runName, InboxID: id, Family: run.PRReview,
		Phase: kelos.PhaseSucceeded, Message: "why", Response: answer, Started: &started}); err != nil {
		t.Fatal(err)
	}
	var message, response, head string
	var at time.Time
	storetest.QueryRow(t, dbURL, `SELECT message, response, started_at, head_sha FROM run_completions`, nil,
		&message, &response, &at, &head)
	if message != "why" || response != tail || !at.Equal(started) || head != "abc" {
		t.Errorf("end %q %d bytes %v %q, want why, the %d-byte tail, the start and abc", message, len(response), at,
			head, len(tail))
	}
	short := store.Completion{Name: "other", InboxID: id, Family: run.PRReview, Phase: kelos.PhaseFailed,
		Response: "short"}
	if err := s.RecordCompletion(ctx, short); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM run_completions WHERE name = 'other' AND response = 'short'
		AND head_sha = '' AND started_at IS NULL`); n != 1 {
		t.Error("a short answer is not kept whole, or a run with no row got a head or a start")
	}
}

// TestObservedRunsReadTheReviewRunsHeadAndReviewer: the observer reads a
// review run's head and reviewer from its identity.
func TestObservedRunsReadTheReviewRunsHeadAndReviewer(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	storetest.Exec(t, dbURL, `UPDATE runs SET identity = identity || '{"head_sha": "abc", "reviewer": "pr-challenger"}'`)
	got, err := s.ObservedRuns(ctx, 10)
	if err != nil || len(got) != 1 || got[0].HeadSHA != "abc" || got[0].Reviewer != "pr-challenger" {
		t.Fatalf("ObservedRuns = %+v, %v; want the head and the reviewer", got, err)
	}
}

// TestRunReadsCarryThePlanRequest: the submitter and the observer read a
// plan run's planning request (and the observer its agent) from its
// identity; any other run has none.
func TestRunReadsCarryThePlanRequest(t *testing.T) {
	s, dbURL := storetest.Open(t)
	recorded(t, s, "k1", "vikunja/comment/1", withTask("p"))
	if r, err := s.RunToSubmit(ctx, runName); err != nil || r.PlanRequest != "" {
		t.Fatalf("RunToSubmit = %+v, %v; want no planning request", r, err)
	}
	storetest.Exec(t, dbURL, `UPDATE runs SET identity = identity || '{"plan_request": "web-r1"}'`)
	if r, err := s.RunToSubmit(ctx, runName); err != nil || r.PlanRequest != "web-r1" {
		t.Errorf("RunToSubmit = %+v, %v; want the planning request", r, err)
	}
	got, err := s.ObservedRuns(ctx, 10)
	if err != nil || len(got) != 1 || got[0].PlanRequest != "web-r1" || got[0].Variant != "claude-opus" {
		t.Fatalf("ObservedRuns = %+v, %v; want the planning request and the agent", got, err)
	}
}
