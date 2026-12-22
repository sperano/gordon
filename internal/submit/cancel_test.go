package submit

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/tasklabel"
)

func agentTask(name, task, role, phase string) kelos.Task {
	return prefixedAgentTask(tasklabel.Prefix, tasklabel.Prefix, name, task, role, phase)
}

// legacyAgentTask is agentTask with the labels of a Task rendered before
// the label rename.
func legacyAgentTask(name, task, role, phase string) kelos.Task {
	return prefixedAgentTask(tasklabel.LegacyPrefix, tasklabel.LegacyPrefix, name, task, role, phase)
}

// prefixedAgentTask is an agent Task with its task label under
// taskPrefix and its role, if any, under rolePrefix.
func prefixedAgentTask(taskPrefix, rolePrefix, name, task, role, phase string) kelos.Task {
	labels := map[string]string{taskPrefix + tasklabel.Task: task}
	if role != "" {
		labels[rolePrefix+tasklabel.Role] = role
	}
	return kelos.Task{Metadata: kelos.Metadata{Name: name, Labels: labels}, Spec: kelos.Spec{Prompt: "x"},
		Status: &kelos.Status{Phase: phase}}
}

// dualPrefixAgentTask is an agent Task without a role whose task label is
// set under both prefixes, as both label selectors select it.
func dualPrefixAgentTask(name, task, phase string) kelos.Task {
	t := agentTask(name, task, "", phase)
	t.Metadata.Labels[tasklabel.LegacyPrefix+tasklabel.Task] = task
	return t
}

func cancelOf(task string, runs ...string) action.Action {
	a := action.New(action.CancelRun, action.Target("task/"+task), "")
	for i, r := range runs {
		if i > 0 {
			a.Detail += ","
		}
		a.Detail += r
	}
	return a
}

// TestCancelDeletesTheLiveAgentTasks: a cancel deletes the task's live
// implementation and discuss Tasks, a limit restart, a legacy
// spawner's and a Task labelled under the legacy prefix included, never
// a follow-up (its role under either prefix), a finished Task or another
// task's.
func TestCancelDeletesTheLiveAgentTasks(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	for _, tk := range []kelos.Task{
		agentTask("vik-7-gordon-impl-opus", "7", "", kelos.PhaseRunning),
		agentTask("vik-7-gordon-discuss-sol-retry1", "7", "", kelos.PhasePending),
		// Started before the vik- scheme, labelled before the label rename.
		legacyAgentTask("vikunja-7-gordon-opus", "7", "", kelos.PhaseRunning),
		legacyAgentTask("vikunja-7-gordon-opus-retry1", "7", "", kelos.PhasePending),
		legacyAgentTask("vikunja-7-gordon-sol-discuss", "7", "", kelos.PhaseRunning),
		// Started before the task id led the name.
		agentTask("vikunja-gordon-claude-sonnet-7", "7", "", kelos.PhaseRunning),
		agentTask("vikunja-discuss-gordon-claude-opus-7", "7", "", kelos.PhaseSucceeded),
		agentTask("vikunja-fu-gordon-7-c1", "7", "task-followup", kelos.PhaseRunning),
		legacyAgentTask("vikunja-fu-gordon-7-c2", "7", "task-followup", kelos.PhaseRunning),
		// A role under either prefix excludes the Task.
		prefixedAgentTask(tasklabel.Prefix, tasklabel.LegacyPrefix, "vik-7-gordon-impl-mixed1", "7", "task-followup",
			kelos.PhaseRunning),
		prefixedAgentTask(tasklabel.LegacyPrefix, tasklabel.Prefix, "vik-7-gordon-impl-mixed2", "7", "task-followup",
			kelos.PhaseRunning),
		// Labelled under both prefixes: both selectors list it, deleted once.
		dualPrefixAgentTask("vik-7-gordon-impl-dual", "7", kelos.PhaseRunning),
		// No role label and named for the task: only the name guard skips it.
		agentTask("vikunja-fu-gordon-7", "7", "", kelos.PhaseRunning),
		agentTask("vikunja-gordon-claude-opus-17", "17", "", kelos.PhaseRunning),
		legacyAgentTask("vik-17-gordon-impl-opus", "17", "", kelos.PhaseRunning),
	} {
		e.kelos.Put(tk)
	}
	c := &Canceller{Store: e.store, Kelos: e.api}
	a := cancelOf("7", "vikunja-7-gordon-opus")
	if applied, err := c.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v", applied, err)
	}
	if err := c.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := []string{"vik-7-gordon-discuss-sol-retry1", "vik-7-gordon-impl-dual", "vik-7-gordon-impl-opus", "vikunja-7-gordon-opus", "vikunja-7-gordon-opus-retry1",
		"vikunja-7-gordon-sol-discuss", "vikunja-gordon-claude-sonnet-7"}
	if got := e.kelos.Deletes(); !slices.Equal(got, want) {
		t.Fatalf("deleted %v, want %v", got, want)
	}
	if applied, err := c.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v", applied, err)
	}
	if err := c.Execute(ctx, cancelOf("7")); err != nil || len(e.kelos.Deletes()) != len(want) {
		t.Fatalf("a second cancellation: %v, deletes %v", err, e.kelos.Deletes())
	}
}

// TestAgentTaskNameMatchesEveryShape: the name guard takes the task's
// implementation, ops, aws-apply, ansible-apply and discuss runs named
// grdn-<Gordon id>-..., vik-<task>-..., notask-<task>-... or
// task-<Gordon id>-..., and in
// the two shapes before it, never a follow-up, review, conflict or
// another task's run.
func TestAgentTaskNameMatchesEveryShape(t *testing.T) {
	cases := map[string]bool{
		"vik-7-gordon-impl-opus":                        true,
		"vik-7-gordon-impl-opus-retry2":                 true,
		"vik-7-gordon-discuss-sol":                      true,
		"vik-7-hollingsworth-ops-opus":                  true,
		"vik-7-hollingsworth-aws-apply-opus":            true,
		"vik-7-hollingsworth-aws-apply-opus-retry1":     true,
		"vik-17-hollingsworth-aws-apply-opus":           false,
		"vik-7-hollingsworth-ansible-apply-opus":        true,
		"vik-7-hollingsworth-ansible-apply-opus-retry1": true,
		"vik-17-hollingsworth-ansible-apply-opus":       false,
		"vik-7-gordon-followup-cmt9":                    false,
		"vik-7-gordon-followup-4-rev9":                  false,
		"vik-7-gordon-challenger-4-01234567":            false,
		"vik-7-gordon-conflict-4-89abcdef-01234567":     false,
		"vik-17-gordon-impl-opus":                       false,
		"vik-7-gordon-impl-":                            false,
		"vik-7-impl-opus":                               false,
		// A restart of a run stored without a Gordon id.
		"notask-7-gordon-impl-opus-retry1":       true,
		"notask-17-gordon-impl-opus-retry1":      false,
		"notask-7-gordon-followup-cmt9":          false,
		"notask-gordon-followup-4-cmt9":          false,
		"notask-7-gordon-conflict-4-89abcdef-01": false,
		// Keyed by the task's Gordon id: the task label ties it.
		"task-900-gordon-impl-opus":                        true,
		"task-900-gordon-discuss-sol-retry1":               true,
		"task-900-hollingsworth-ops-opus":                  true,
		"task-900-gordon-followup-cmt9":                    false,
		"task-900-gordon-followup-4-rev9":                  false,
		"task-900-gordon-conflict-4-89abcdef-01234567":     false,
		"task-900-impl-opus":                               false,
		"task-x-gordon-impl-opus":                          false,
		"grdn-900-gordon-impl-opus":                        true,
		"grdn-900-hollingsworth-ansible-apply-opus-retry1": true,
		"grdn-900-gordon-followup-cmt9":                    false,
		"grdn-900-gordon-challenger-4-01234567":            false,
		"grdn-x-gordon-impl-opus":                          false,
		"xgrdn-900-gordon-impl-opus":                       false,
		"vikunja-7-gordon-opus":                            true,
		"vikunja-7-gordon-opus-retry2":                     true,
		"vikunja-7-gordon-sol-discuss":                     true,
		"vikunja-ops-7-hollingsworth-opus":                 true,
		"vikunja-gordon-claude-opus-7":                     true,
		"vikunja-gordon-claude-opus-7-retry1":              true,
		"vikunja-discuss-gordon-gpt-sol-7":                 true,
		"vikunja-ops-hollingsworth-claude-opus-7":          true,
		"vikunja-fu-gordon-7-c1":                           false,
		"vikunja-fu-gordon-7":                              false,
		"vikunja-17-gordon-opus":                           false,
		"vikunja-gordon-claude-opus-17":                    false,
		"vikunja-7":                                        false,
		"vikunja-7-":                                       false,
	}
	re := agentTaskName("7")
	for name, want := range cases {
		if got := re.MatchString(name); got != want {
			t.Errorf("agentTaskName(7) matches %q = %v, want %v", name, got, want)
		}
	}
}

// recreateOnList is the Kelos API with a legacy spawner recreating a
// listed Task under its name right after the list.
type recreateOnList struct {
	Deleter
	srv  interface{ Put(kelos.Task) }
	task kelos.Task
}

func (r recreateOnList) List(ctx context.Context, selector string) ([]kelos.Task, error) {
	tasks, err := r.Deleter.List(ctx, selector)
	r.srv.Put(r.task) // a new uid under the same name
	return tasks, err
}

// TestCancelNeverDeletesATaskRecreatedSinceTheList: the delete is
// preconditioned on the listed uid, so the newer Task stays and the
// cancellation is retried (not dead-lettered) to list it again.
func TestCancelNeverDeletesATaskRecreatedSinceTheList(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	tk := agentTask("vikunja-gordon-claude-opus-7", "7", "", kelos.PhaseRunning)
	e.kelos.Put(tk)
	c := &Canceller{Store: e.store, Kelos: recreateOnList{Deleter: e.api, srv: e.kelos, task: tk}}
	err := c.Execute(ctx, cancelOf("7"))
	var ke *kelos.Error
	if !errors.As(err, &ke) || ke.Status != http.StatusConflict || ke.Reason != kelostest.ReasonConflict ||
		outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want a retried Conflict", err)
	}
	if got := e.kelos.Deletes(); len(got) != 0 {
		t.Fatalf("deleted %v, a Task the list never saw", got)
	}
}

// TestCancelledRunIsNeverCreated: a cancel before the queued submission
// ran finishes the run; the submission then creates nothing.
func TestCancelledRunIsNeverCreated(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	c := &Canceller{Store: e.store, Kelos: e.api}
	if err := c.Execute(ctx, cancelOf("1624", name)); err != nil {
		t.Fatal(err)
	}
	e.perform(t)
	if creates := e.kelos.Creates(); len(creates) != 0 {
		t.Fatalf("created %d Tasks for a cancelled run", len(creates))
	}
	if st, _, msg := e.action(t, name); st != store.ActionDone || msg != "cancelled: run stopped" {
		t.Fatalf("submission %s %q, want done, cancelled", st, msg)
	}
	if st, _ := e.run(t, name); st != "finished" {
		t.Fatalf("run %s, want finished", st)
	}
}

// cancelOnAdmission is the store with a cancel landing between the
// submission's first read of its run and its admission lock.
type cancelOnAdmission struct {
	*store.Store
	name string
}

func (c cancelOnAdmission) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	if _, err := c.CancelRuns(ctx, []string{c.name}); err != nil {
		return err
	}
	return c.Store.WithAdmission(ctx, fn)
}

// TestRunCancelledDuringAdmissionIsNotCreated: the submission reads its
// run again under the admission lock, so a cancellation after its first
// read creates nothing, and the submission is recorded cancelled, as one
// cancelled before it was claimed.
func TestRunCancelledDuringAdmissionIsNotCreated(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	e.exec.Runs = cancelOnAdmission{Store: e.store, name: name}
	e.perform(t)
	if creates := e.kelos.Creates(); len(creates) != 0 {
		t.Fatalf("created %d Tasks after the cancellation", len(creates))
	}
	if !strings.Contains(e.logs.String(), "run stopped before its Task was created") {
		t.Fatalf("the in-lock re-read did not stop it: %s", e.logs.String())
	}
	if st, _, msg := e.action(t, name); st != store.ActionDone || msg != "cancelled: run stopped" {
		t.Fatalf("submission %s %q, want done, cancelled: run stopped", st, msg)
	}
}

// TestUncheckedRunCancelledDuringAdmissionIsNotCreated: an implementation
// run with no limit and no branch also reads its run again under the lock.
func TestUncheckedRunCancelledDuringAdmissionIsNotCreated(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	storetest.Exec(t, e.dbURL, `UPDATE runs SET task = task #- '{spec,branch}'`)
	e.exec.Runs = cancelOnAdmission{Store: e.store, name: name}
	err := e.exec.Execute(ctx, action.New(action.SubmitTask, action.KelosTask("kelos-agents", name), ""))
	if !outcome.IsCancelled(err) {
		t.Fatalf("Execute = %v, want cancelled", err)
	}
	if creates := e.kelos.Creates(); len(creates) != 0 {
		t.Fatalf("created %d Tasks after the cancellation", len(creates))
	}
}

// submitOnAdmission is the store with another submitter creating the
// run's Task between the submission's first read and its admission lock.
type submitOnAdmission struct {
	*store.Store
	name    string
	inboxID int64
}

func (s submitOnAdmission) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	if err := s.RunSubmitted(ctx, s.name, s.inboxID, "uid-other", kelos.PhaseRunning); err != nil {
		return err
	}
	return s.Store.WithAdmission(ctx, fn)
}

// TestRunSubmittedDuringAdmissionIsNotLoggedStopped: a run another
// submitter created is skipped and logged as already submitted.
func TestRunSubmittedDuringAdmissionIsNotLoggedStopped(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	r, err := e.store.RunToSubmit(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	e.exec.Runs = submitOnAdmission{Store: e.store, name: name, inboxID: r.InboxID}
	if err := e.exec.Execute(ctx, action.New(action.SubmitTask, action.KelosTask("kelos-agents", name), "")); err != nil {
		t.Fatal(err)
	}
	logs := e.logs.String()
	if len(e.kelos.Creates()) != 0 || !strings.Contains(logs, "run already submitted by another submitter") ||
		strings.Contains(logs, "run stopped before its Task was created") {
		t.Fatalf("creates %d, logs: %s", len(e.kelos.Creates()), logs)
	}
}

// TestRecoverFinishesTheRuns: a retry recovered with no live agent Task
// still finishes the queued run its first attempt did not, so its
// submission creates nothing.
func TestRecoverFinishesTheRuns(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	name := e.implement(t, implementID, "claude-opus")
	c := &Canceller{Store: e.store, Kelos: e.api}
	if applied, err := c.Recover(ctx, cancelOf("1624", name)); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
	if st, _ := e.run(t, name); st != "finished" {
		t.Fatalf("run %s after Recover, want finished", st)
	}
	e.perform(t)
	if creates := e.kelos.Creates(); len(creates) != 0 {
		t.Fatalf("created %d Tasks for a recovered cancellation", len(creates))
	}
}

func TestCancelRefusesOtherTargets(t *testing.T) {
	c := &Canceller{}
	for _, target := range []action.Target{"task/comment/7", "vikunja/task/7"} {
		err := c.Execute(ctx, action.New(action.CancelRun, target, ""))
		want := "permanent: malformed run cancellation: cancel-run " + string(target)
		if !outcome.IsPermanent(err) || err.Error() != want {
			t.Errorf("Execute(%s) = %v, want permanent %q", target, err, want)
		}
	}
}

// listFails is a Kelos API whose List fails with err.
type listFails struct {
	Deleter
	err error
}

func (l listFails) List(context.Context, string) ([]kelos.Task, error) { return nil, l.err }

// kelosFailures are the two kinds of a failed Kelos call: a refusal no
// retry helps, and an outage a retry may.
var kelosFailures = []struct {
	name      string
	err       error
	permanent bool
}{
	{"refused", &kelos.Error{Status: http.StatusForbidden}, true},
	{"unavailable", &kelos.Error{Status: http.StatusServiceUnavailable}, false},
}

// TestCancelListFailure: when the live Tasks cannot be listed, Execute
// deletes nothing and returns the error, permanent for a refusal, and
// Recover reports the cancel not applied.
func TestCancelListFailure(t *testing.T) {
	for _, f := range kelosFailures {
		t.Run(f.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			e.kelos.Put(agentTask("vik-7-gordon-impl-opus", "7", "", kelos.PhaseRunning))
			c := &Canceller{Store: e.store, Kelos: listFails{Deleter: e.api, err: f.err}}
			a := cancelOf("7", "vik-7-gordon-impl-opus")
			if err := c.Execute(ctx, a); !errors.Is(err, f.err) || outcome.IsPermanent(err) != f.permanent {
				t.Fatalf("Execute = %v, want %v, permanent %v", err, f.err, f.permanent)
			}
			if applied, err := c.Recover(ctx, a); applied || !errors.Is(err, f.err) {
				t.Fatalf("Recover = %v, %v; want not applied, %v", applied, err, f.err)
			}
			if got := e.kelos.Deletes(); len(got) != 0 {
				t.Fatalf("deleted %v, want none", got)
			}
		})
	}
}

// deleteFails is a Kelos API whose Delete fails with err.
type deleteFails struct {
	Deleter
	err error
}

func (d deleteFails) Delete(context.Context, string, string) error { return d.err }

// TestCancelDeleteFailure: a refused delete is permanent, any other is
// retried.
func TestCancelDeleteFailure(t *testing.T) {
	for _, f := range kelosFailures {
		t.Run(f.name, func(t *testing.T) {
			e := newEnv(t, dispatch.Limits{})
			e.kelos.Put(agentTask("vik-7-gordon-impl-opus", "7", "", kelos.PhaseRunning))
			c := &Canceller{Store: e.store, Kelos: deleteFails{Deleter: e.api, err: f.err}}
			err := c.Execute(ctx, cancelOf("7", "vik-7-gordon-impl-opus"))
			if !errors.Is(err, f.err) || outcome.IsPermanent(err) != f.permanent {
				t.Fatalf("Execute = %v, want %v, permanent %v", err, f.err, f.permanent)
			}
		})
	}
}
