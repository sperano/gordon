package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedRestartRun records run name of family on task key 5 or, with
// gordon set, on a pull request of Gordon id 9, created at minute,
// with its state, phase and stored Task.
func seedRestartRun(t *testing.T, dbURL, name string, family run.Family, gordon bool, minute int, state, phase string,
	task *kelos.Task) {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('command', $1, 'command/task', 'command/task/5', '{}', '{}') RETURNING id`,
		[]any{"seed/" + name}, &inbox)
	identity := `{"task_id": 5, "gordon_task_id": 9, "variant": "claude-opus"}`
	if gordon {
		identity = `{"gordon_task_id": 9, "pr": 12, "head_sha": "abc"}`
	}
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, phase, task, created_at)
		VALUES ($1, $2, $3, $4::jsonb || jsonb_build_object('family', $2::text), '{"model": "opus"}', $5, $6, $7,
			'2026-12-17T10:00:00Z'::timestamptz + make_interval(mins => $8))`,
		name, string(family), inbox, identity, state, phase, task, minute)
}

// TestLatestRunOfARestart: a task's latest run of the families a
// restart restarts is its most recently created one, by its task key or,
// for a run on its pull request, its Gordon id, with its state, phase,
// identity, profile and stored Task; a newer run of another family
// (post-merge steps) is none of them; of runs created at once, the first
// by name; a task with none has no name.
func TestLatestRunOfARestart(t *testing.T) {
	s, dbURL := storetest.Open(t)
	latest := func(task, gordon int64) route.LatestRun {
		t.Helper()
		l, err := s.LatestRun(ctx, task, gordon)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := latest(5, 9); l.Name != "" {
		t.Fatalf("no run: %+v", l)
	}
	built := &kelos.Task{Metadata: kelos.Metadata{Name: "impl"}, Spec: kelos.Spec{Prompt: "p"}}
	seedRestartRun(t, dbURL, "impl", run.TaskImplement, false, 1, "finished", kelos.PhaseFailed, built)
	l := latest(5, 9)
	if l.Name != "impl" || !l.Finished || l.Phase != kelos.PhaseFailed || l.InboxID == 0 ||
		l.Identity.TaskID != 5 || l.Identity.Family != run.TaskImplement || l.Profile.Model != "opus" ||
		l.Task == nil || l.Task.Spec.Prompt != "p" {
		t.Fatalf("latest %+v", l)
	}
	seedRestartRun(t, dbURL, "review", run.PRReview, true, 2, "active", kelos.PhaseRunning, nil)
	if l := latest(5, 9); l.Name != "review" || l.Finished || l.Task != nil || l.Identity.PR != 12 {
		t.Errorf("a review on its pull request: %+v", l)
	}
	if l := latest(5, 0); l.Name != "impl" {
		t.Errorf("without a Gordon id, the runs by task key alone: %+v", l)
	}
	seedRestartRun(t, dbURL, "steps", run.PostMergeSteps, false, 3, "finished", kelos.PhaseFailed, nil)
	if l := latest(5, 9); l.Name != "review" {
		t.Errorf("post-merge steps are restarted: %+v", l)
	}
	seedRestartRun(t, dbURL, "tie-b", run.TaskFollowUp, false, 4, "finished", kelos.PhaseFailed, nil)
	seedRestartRun(t, dbURL, "tie-a", run.TaskFollowUp, false, 4, "finished", kelos.PhaseFailed, nil)
	if l := latest(5, 9); l.Name != "tie-a" {
		t.Errorf("runs created at once, the first by name as the task page lists them: %+v", l)
	}
	if l := latest(6, 10); l.Name != "" {
		t.Errorf("another task's: %+v", l)
	}
}
