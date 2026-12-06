package store_test

import (
	"reflect"

	"github.com/jackc/pgx/v5"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// stepsTask is the Vikunja task these tests declare steps for; stepsMerge
// its pull request's merge commit.
const (
	stepsTask  = 5
	stepsMerge = "0123456789abcdef0123456789abcdef01234567"
)

var (
	planStep  = profile.Step{Recipe: "onboard-apply", Args: []string{"plan"}}
	applyStep = profile.Step{Recipe: "onboard-apply", Args: []string{"apply", "x=1"}, AfterApp: "gordon"}
)

// bindDecision is a merge-close that binds task 5's declared steps.
func bindDecision() route.Decision {
	return bindMergeDecision(stepsMerge)
}

// bindMergeDecision is a merge-close that binds task 5's declared steps
// to the merge commit sha.
func bindMergeDecision(sha string) route.Decision {
	return route.Decision{Outcome: route.Act, BindSteps: &route.StepBinding{TaskID: stepsTask, SHA: sha,
		Repository: "sperano/gordon", PR: 57}}
}

// stepRunDecision dispatches attempt attempt of step pos of the merge.
func stepRunDecision(pos, attempt int) (route.Decision, string) {
	id := run.Identity{Family: run.PostMergeSteps, Project: "gordon", Workspace: "gordon", TaskID: stepsTask,
		Step: pos, Attempt: attempt, HeadSHA: stepsMerge}
	submit := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, id.Name()), "")
	return route.Decision{Outcome: route.Dispatch, Families: []route.FamilyDecision{{Family: run.PostMergeSteps,
		Project: "gordon", Outcome: route.Dispatch, Runs: []route.Run{{Name: id.Name(), Identity: id}},
		Actions: []action.Action{submit}}}}, id.Name()
}

func TestDeclareAndBindSteps(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if got, err := s.TaskSteps(ctx, stepsTask); err != nil || len(got.Declared) != 0 || got.Merge != nil {
		t.Fatalf("no steps = %+v, %v", got, err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{{Recipe: "old"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep, applyStep}); err != nil {
		t.Fatal(err)
	}
	got, err := s.TaskSteps(ctx, stepsTask)
	if err != nil || !reflect.DeepEqual(got.Declared, []profile.Step{planStep, applyStep}) || got.Merge != nil {
		t.Fatalf("declared = %+v, %v; want the latest declaration only", got, err)
	}
	completeWith(t, s, "merge", bindDecision(), store.Transcript{})
	completeWith(t, s, "merge-again", bindDecision(), store.Transcript{}) // a redelivered merge-close
	got, err = s.TaskSteps(ctx, stepsTask)
	want := &route.StepsMerge{SHA: stepsMerge, Repository: "sperano/gordon", PR: 57, Steps: []route.BoundStep{
		{Step: planStep, Position: 1}, {Step: applyStep, Position: 2}}}
	if err != nil || len(got.Declared) != 0 || !reflect.DeepEqual(got.Merge, want) {
		t.Fatalf("bound = %+v %+v, %v; want %+v", got.Declared, got.Merge, err, want)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{{Recipe: "next"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TaskSteps(ctx, stepsTask); len(got.Declared) != 1 || !reflect.DeepEqual(got.Merge, want) {
		t.Fatalf("a declaration after the merge = %+v; want it declared beside the bound steps", got)
	}
	declared := []entry{
		{Task: stepsTask, Source: "gordon", Kind: "step", Author: "agent", Detail: "declared", Body: "just old"},
		{Task: stepsTask, Source: "gordon", Kind: "step", Author: "agent", Detail: "declared",
			Body: "just onboard-apply plan\njust onboard-apply apply x=1 (after ArgoCD synced gordon)"},
		{Task: stepsTask, Source: "gordon", Kind: "step", Author: "agent", Detail: "declared", Body: "just next"},
	}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, declared) {
		t.Fatalf("entries\n%+v\nwant\n%+v", got, declared)
	}
}

func TestStepRunsAndTheirLogs(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep, applyStep}); err != nil {
		t.Fatal(err)
	}
	completeWith(t, s, "merge", bindDecision(), store.Transcript{})
	dec, first := stepRunDecision(1, 1)
	id := completeWith(t, s, "go", dec, store.Transcript{})
	if err := s.ObserveRun(ctx, first, id, true, kelos.PhaseFailed); err != nil {
		t.Fatal(err)
	}
	dec, retry := stepRunDecision(1, 2)
	id = completeWith(t, s, "go-again", dec, store.Transcript{})
	got, err := s.TaskSteps(ctx, stepsTask)
	if err != nil || got.Merge.Steps[0].Run != (route.StepRun{Name: retry, Attempt: 2}) || got.Merge.Steps[1].Run.Attempt != 0 {
		t.Fatalf("steps = %+v, %v; want the second attempt running", got.Merge, err)
	}
	if err := s.ObserveRun(ctx, retry, id, true, kelos.PhaseSucceeded); err != nil {
		t.Fatal(err)
	}
	got, _ = s.TaskSteps(ctx, stepsTask)
	if want := (route.StepRun{Name: retry, Attempt: 2, Finished: true, Phase: kelos.PhaseSucceeded}); got.Merge.Steps[0].Run != want {
		t.Fatalf("step 1 run %+v, want %+v", got.Merge.Steps[0].Run, want)
	}
	l := store.StepLog{Task: stepsTask, Project: 147, Run: retry, Phase: kelos.PhaseSucceeded, Log: "planned\x00 ok"}
	for range 2 {
		if err := s.RecordStepLog(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	logs := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'step' AND detail = 'Succeeded'
		AND ref = $1 AND body = 'just onboard-apply plan'||chr(10)||chr(10)||'planned ok'`, retry)
	if logs != 1 {
		t.Fatalf("%d log entries, want one, its NUL dropped", logs)
	}
	asked, err := store.TaskUpdate(stepsTask, 147, event.Synthetic{Requeue: "step/" + retry})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1`, asked.DeliveryKey); n != 1 {
		t.Fatalf("%d decisions asked of the task, want one", n)
	}
}

// TestManualStepsFlagFollowsPendingSteps: the task sync's manual-steps
// flag is set by the label or by steps left on an open task.
func TestManualStepsFlagFollowsPendingSteps(t *testing.T) {
	s, _ := storetest.Open(t)
	sync := func(status store.TaskStatus) bool {
		t.Helper()
		if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, status)}, nil); err != nil {
			t.Fatal(err)
		}
		_, row, err := s.TaskByVikunjaID(ctx, stepsTask)
		if err != nil {
			t.Fatal(err)
		}
		return row.ManualSteps
	}
	if sync(store.StatusRunning) {
		t.Fatal("flag set with no steps")
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep}); err != nil {
		t.Fatal(err)
	}
	if !sync(store.StatusRunning) {
		t.Fatal("flag not set by declared steps")
	}
	completeWith(t, s, "merge", bindDecision(), store.Transcript{})
	if !sync(store.StatusWaitingOnYou) {
		t.Fatal("flag not set by a bound step that did not run")
	}
	if sync(store.StatusWontDo) {
		t.Fatal("flag set on a closed task")
	}
	dec, name := stepRunDecision(1, 1)
	id := completeWith(t, s, "go", dec, store.Transcript{})
	if err := s.ObserveRun(ctx, name, id, true, kelos.PhaseSucceeded); err != nil {
		t.Fatal(err)
	}
	if sync(store.StatusRunning) {
		t.Fatal("flag set once every step succeeded")
	}
}

// TestDeclaringStepsSetsTheManualStepsFlag: a declaration sets the
// flag of an open task's row at once; only the task sync clears it.
func TestDeclaringStepsSetsTheManualStepsFlag(t *testing.T) {
	s, _ := storetest.Open(t)
	flag := func() bool {
		t.Helper()
		_, row, err := s.TaskByVikunjaID(ctx, stepsTask)
		if err != nil {
			t.Fatal(err)
		}
		return row.ManualSteps
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep}); err != nil {
		t.Fatal(err)
	}
	if !flag() {
		t.Fatal("flag not set by a declaration before the task sync")
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", nil); err != nil {
		t.Fatal(err)
	}
	if !flag() {
		t.Fatal("clearing the steps cleared the flag; the label it also stands for is unknown there")
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	if flag() {
		t.Fatal("the task sync kept the flag of cleared steps")
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusDone)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep}); err != nil {
		t.Fatal(err)
	}
	if flag() {
		t.Fatal("a declaration set the flag of a done task")
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusWontDo)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep}); err != nil {
		t.Fatal(err)
	}
	if flag() {
		t.Fatal("a declaration set the flag of a won't-do task")
	}
}

// TestPendingStepTasksListsOnlySyncWaits: the steps-wait window holds
// only open tasks whose next step names an Application and has not run.
func TestPendingStepTasksListsOnlySyncWaits(t *testing.T) {
	s, _ := storetest.Open(t)
	pending := func() []store.StepTask {
		t.Helper()
		got, err := s.PendingStepTasks(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep, applyStep}); err != nil {
		t.Fatal(err)
	}
	if got := pending(); len(got) != 0 {
		t.Fatalf("declared, unbound steps are pending: %+v", got)
	}
	completeWith(t, s, "merge", bindDecision(), store.Transcript{})
	if got := pending(); len(got) != 0 {
		t.Fatalf("a next step with no Application is pending: %+v", got)
	}
	dec, plan := stepRunDecision(1, 1)
	id := completeWith(t, s, "go", dec, store.Transcript{})
	if err := s.ObserveRun(ctx, plan, id, true, kelos.PhaseSucceeded); err != nil {
		t.Fatal(err)
	}
	if got, want := pending(), []store.StepTask{{Task: stepsTask, Project: "gordon"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pending = %+v, want %+v", got, want)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusWontDo)}, nil); err != nil {
		t.Fatal(err)
	}
	if got := pending(); len(got) != 0 {
		t.Fatalf("a closed task's steps are pending: %+v", got)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	dec, apply := stepRunDecision(2, 1)
	id = completeWith(t, s, "go-apply", dec, store.Transcript{})
	if got := pending(); len(got) != 0 {
		t.Fatalf("a running step is pending: %+v", got)
	}
	if err := s.ObserveRun(ctx, apply, id, true, kelos.PhaseFailed); err != nil {
		t.Fatal(err)
	}
	if got := pending(); len(got) != 0 {
		t.Fatalf("a failed step waiting for the go is pending: %+v", got)
	}
}

// TestPendingStepTasksFollowsTheLatestMerge: only the latest merge's
// next step decides whether the task waits for a sync; an earlier
// merge's step left waiting does not.
func TestPendingStepTasksFollowsTheLatestMerge(t *testing.T) {
	const (
		secondMerge = "1123456789abcdef0123456789abcdef01234567"
		thirdMerge  = "2123456789abcdef0123456789abcdef01234567"
	)
	s, _ := storetest.Open(t)
	pending := func() []store.StepTask {
		t.Helper()
		got, err := s.PendingStepTasks(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	declareAndBind := func(name, sha string, steps ...profile.Step) {
		t.Helper()
		if err := s.DeclareSteps(ctx, stepsTask, "agent", steps); err != nil {
			t.Fatal(err)
		}
		completeWith(t, s, name, bindMergeDecision(sha), store.Transcript{})
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	declareAndBind("merge", stepsMerge, applyStep)
	want := []store.StepTask{{Task: stepsTask, Project: "gordon"}}
	if got := pending(); !reflect.DeepEqual(got, want) {
		t.Fatalf("first merge: pending = %+v, want %+v", got, want)
	}
	declareAndBind("merge-2", secondMerge, planStep)
	if got := pending(); len(got) != 0 {
		t.Fatalf("an earlier merge's sync wait is pending after a merge without one: %+v", got)
	}
	declareAndBind("merge-3", thirdMerge, applyStep)
	if got := pending(); !reflect.DeepEqual(got, want) {
		t.Fatalf("latest merge waits: pending = %+v, want %+v", got, want)
	}
}

func TestStepsGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{planStep}); err != nil {
		t.Fatalf("worker DeclareSteps: %v", err)
	}
	if err := ws.DeclareSteps(ctx, stepsTask, "agent", []profile.Step{applyStep}); err != nil {
		t.Fatalf("worker DeclareSteps replacing: %v", err)
	}
	accept(t, owner, "merge")
	if _, err := ws.Complete(ctx, claimOne(t, ws, "w").Lease, bindDecision()); err != nil {
		t.Fatalf("worker binding: %v", err)
	}
	if got, err := ws.TaskSteps(ctx, stepsTask); err != nil || got.Merge == nil {
		t.Fatalf("worker TaskSteps = %+v, %v", got, err)
	}
	if _, err := ws.PendingStepTasks(ctx, 10); err != nil {
		t.Fatalf("worker PendingStepTasks: %v", err)
	}
	if _, err := ws.SyncTasks(ctx, []store.TaskRow{taskRow(stepsTask, store.StatusRunning)}, nil); err != nil {
		t.Fatalf("worker SyncTasks: %v", err)
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	if _, err := wconn.Exec(ctx, `UPDATE post_merge_steps SET recipe = 'other'`); !denied(err) {
		t.Errorf("worker recipe update = %v, want permission denied", err)
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	if _, err := rconn.Exec(ctx, `SELECT 1 FROM post_merge_steps`); !denied(err) {
		t.Errorf("receiver read = %v, want permission denied", err)
	}
}

// TestStepKindCheckIsValidated: 0007 adds the step kind NOT VALID and
// 0008 validates it.
func TestStepKindCheckIsValidated(t *testing.T) {
	_, dbURL := storetest.Open(t)
	if got := count(t, dbURL, `SELECT count(*) FROM pg_constraint
		WHERE conname = 'transcript_entries_kind_check' AND convalidated`); got != 1 {
		t.Fatalf("%d validated kind checks, want 1", got)
	}
}
