package submit

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// followUp records a follow-up of the implementation run src's task for
// comment, as a decision of its own (a new inbox row, later than src's):
// src's built Task under the follow-up's name with no branch, so only the
// task's responders can hold it back, and its pending submission. It
// returns the run's name.
func (e *env) followUp(t *testing.T, src string, task, comment int64) string {
	t.Helper()
	name := "vik-" + strconv.FormatInt(task, 10) + "-gordon-followup-cmt" + strconv.FormatInt(comment, 10)
	var inbox int64
	storetest.QueryRow(t, e.dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('vikunja', $1, 'task.comment.created', 'vikunja/project/147', '{}', '{}') RETURNING id`,
		[]any{"seed/comment/" + name}, &inbox)
	storetest.Exec(t, e.dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, task)
		SELECT $1, 'task-followup', project, $2,
			jsonb_build_object('family', 'task-followup', 'project', 'gordon', 'variant', 'claude-opus',
				'task_id', $3::bigint, 'comment_id', $4::bigint),
			profile, jsonb_set(task, '{metadata,name}', to_jsonb($1::text)) #- '{spec,branch}'
		FROM runs WHERE name = $5`, name, inbox, task, comment, src)
	sub := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, name), "")
	storetest.Exec(t, e.dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, project)
		VALUES ($1, $2, $3, $4, 'task-followup', 'gordon')`, inbox, sub.Key, string(sub.Kind), string(sub.Target))
	return name
}

// messageFollowUp is followUp for a Gordon-owned message: the run is
// named after the message and its identity carries no comment.
func (e *env) messageFollowUp(t *testing.T, src string, task, message int64) string {
	t.Helper()
	byComment := e.followUp(t, src, task, message)
	name := "vik-" + strconv.FormatInt(task, 10) + "-gordon-followup-msg" + strconv.FormatInt(message, 10)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET name = $1, task = jsonb_set(task, '{metadata,name}', to_jsonb($1::text)),
		identity = identity - 'comment_id' || jsonb_build_object('message_id', $2::bigint) WHERE name = $3`,
		name, message, byComment)
	was, now := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, byComment), ""),
		action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, name), "")
	storetest.Exec(t, e.dbURL, `UPDATE actions SET key = $1, target = $2 WHERE key = $3`, now.Key, string(now.Target), was.Key)
	return name
}

// allHolds records every hold it is told of, with the held run.
type allHolds struct{ got []notice.Hold }

func (h *allHolds) Held(_ context.Context, r store.SubmitRun, hold notice.Hold) error {
	if r.Name == hold.Run && r.TaskID == implementID {
		h.got = append(h.got, hold)
	}
	return nil
}

func (e *env) created() []string {
	var names []string
	for _, c := range e.kelos.Creates() {
		names = append(names, c.Metadata.Name)
	}
	return names
}

// TestFollowUpWaitsForTheTasksLiveRun: a follow-up without a branch waits
// while its task's implementation runs in Kelos, uncounted, the hook told
// of a task hold, and starts once that run finished.
func TestFollowUpWaitsForTheTasksLiveRun(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	h := &allHolds{}
	e.exec.Holds = h
	fu := e.messageFollowUp(t, impl, implementID, 9001)
	e.perform(t)
	st, attempts, msg := e.action(t, fu)
	if st != store.ActionPending || attempts != 0 || msg != "task answered first by "+impl ||
		e.submissions(ResultTask) != 1 ||
		testutil.ToFloat64(e.metrics.Deferred.WithLabelValues(store.QueueActions, LimitTask)) != 1 {
		t.Fatalf("follow-up during the run: %s, %d attempts, %q; want held for the task", st, attempts, msg)
	}
	want := []notice.Hold{{Run: fu, Reason: notice.HoldTask, Holder: impl, Retractable: true}}
	if !slices.Equal(h.got, want) {
		t.Fatalf("holds %+v, want %+v", h.got, want)
	}
	e.kelos.SetPhase(impl, kelos.PhaseSucceeded)
	e.due(t)
	e.perform(t)
	if st, _, _ := e.action(t, fu); st != store.ActionDone || !slices.Equal(e.created(), []string{impl, fu}) {
		t.Fatalf("after the run ended: %s, created %v", st, e.created())
	}
}

// TestQueuedMessagesStartInTheOrderTheyCame: two follow-ups queued behind
// a live run; once it ends only the earlier starts, the later waiting for
// it, whichever submission the outbox runs first.
func TestQueuedMessagesStartInTheOrderTheyCame(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	first := e.followUp(t, impl, implementID, 9001)
	second := e.followUp(t, impl, implementID, 9002)
	e.perform(t)
	e.kelos.SetPhase(impl, kelos.PhaseSucceeded)
	e.due(t)
	e.perform(t)
	if st, _, msg := e.action(t, second); st != store.ActionPending || msg != "task answered first by "+first ||
		!slices.Equal(e.created(), []string{impl, first}) {
		t.Fatalf("later message %s %q, created %v; want it behind the earlier", st, msg, e.created())
	}
	e.kelos.SetPhase(first, kelos.PhaseFailed)
	e.due(t)
	e.perform(t)
	if st, _, _ := e.action(t, second); st != store.ActionDone || !slices.Equal(e.created(), []string{impl, first, second}) {
		t.Fatalf("after the earlier answered: %s, created %v", st, e.created())
	}
}

// TestEarlierQueuedMessageHoldsWithoutALiveRun: with no run live, a
// follow-up still waits for one of its task queued before it.
func TestEarlierQueuedMessageHoldsWithoutALiveRun(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	first := e.followUp(t, impl, implementID, 9001)
	second := e.followUp(t, impl, implementID, 9002)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'done' WHERE target = $1`,
		string(action.KelosTask(route.KelosNamespace, impl)))
	// The later one's submission runs while the earlier one's is pending.
	later := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, second), "")
	if err := e.exec.Execute(ctx, later); err == nil || err.Error() != "deferred: task answered first by "+first {
		t.Fatalf("later submission = %v, want held behind %s", err, first)
	}
	if len(e.kelos.Creates()) != 0 {
		t.Fatalf("created %v, want nothing", e.created())
	}
}

// TestFinishedOrDeadLetteredRunsHoldNothing: a finished run of the task, a
// submitting one whose submission dead-lettered, and a live run of
// another task hold no follow-up back.
func TestFinishedOrDeadLetteredRunsHoldNothing(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	other := e.implement(t, 77, "claude-opus")
	e.perform(t)
	impl := e.implement(t, implementID, "claude-opus")
	dead := e.followUp(t, impl, implementID, 9001)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'failed' WHERE target = ANY($1)`,
		[]string{string(action.KelosTask(route.KelosNamespace, dead)), string(action.KelosTask(route.KelosNamespace, impl))})
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
	e.kelos.Put(running(impl, "claude-opus", "gordon", "", kelos.PhaseRunning))
	fu := e.followUp(t, impl, implementID, 9002)
	e.perform(t)
	if st, _, msg := e.action(t, fu); st != store.ActionDone || !slices.Equal(e.created(), []string{other, fu}) {
		t.Fatalf("follow-up %s %q, created %v; want created", st, msg, e.created())
	}
}

// TestLiveTaskOfASubmittingRunHolds: a responder whose Task Kelos runs
// though the store still records it submitting (its create landed, not
// yet recorded) holds the follow-up back.
func TestLiveTaskOfASubmittingRunHolds(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'done' WHERE target = $1`,
		string(action.KelosTask(route.KelosNamespace, impl)))
	e.kelos.Put(running(impl, "claude-opus", "gordon", "", kelos.PhasePending))
	fu := e.followUp(t, impl, implementID, 9001)
	e.perform(t)
	if st, _, msg := e.action(t, fu); st != store.ActionPending || msg != "task answered first by "+impl {
		t.Fatalf("follow-up %s %q, want held by the created Task", st, msg)
	}
}

// TestResponderWithoutLimitOrBranchTakesTheAdmission: two follow-ups of
// one task, with no variant limit and no branch, are each checked under
// the lock, so the second does not pass the check the first one fills:
// one is created, the other held behind it.
func TestResponderWithoutLimitOrBranchTakesTheAdmission(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	runs := &countingRuns{Runs: e.store}
	e.exec.Runs = runs
	impl := e.implement(t, implementID, "claude-opus")
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'done' WHERE target = $1`,
		string(action.KelosTask(route.KelosNamespace, impl)))
	first := e.followUp(t, impl, implementID, 9001)
	second := e.followUp(t, impl, implementID, 9002)
	e.perform(t)
	if st, _, msg := e.action(t, second); st != store.ActionPending || msg != "task answered first by "+first {
		t.Fatalf("second follow-up %s %q, want held behind %s", st, msg, first)
	}
	if st, _, _ := e.action(t, first); st != store.ActionDone || runs.admissions.Load() != 2 ||
		!slices.Equal(e.created(), []string{first}) {
		t.Fatalf("first follow-up %s with %d admissions, created %v; want it alone created, both admitted", st,
			runs.admissions.Load(), e.created())
	}
}

// TestMessageFollowUpWaitsLikeAComments: the follow-up of a message sent
// through Gordon waits behind its task's live run as a comment's does,
// its hold offering the retract command, and starts once that run ended.
func TestMessageFollowUpWaitsLikeAComments(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	h := &allHolds{}
	e.exec.Holds = h
	fu := e.messageFollowUp(t, impl, implementID, 42)
	e.perform(t)
	if st, attempts, msg := e.action(t, fu); st != store.ActionPending || attempts != 0 || msg != "task answered first by "+impl {
		t.Fatalf("message follow-up during the run: %s, %d attempts, %q; want held for the task", st, attempts, msg)
	}
	want := []notice.Hold{{Run: fu, Reason: notice.HoldTask, Holder: impl, Retractable: true}}
	if !slices.Equal(h.got, want) {
		t.Fatalf("holds %+v, want %+v", h.got, want)
	}
	e.kelos.SetPhase(impl, kelos.PhaseSucceeded)
	e.due(t)
	e.perform(t)
	if st, _, _ := e.action(t, fu); st != store.ActionDone || !slices.Equal(e.created(), []string{impl, fu}) {
		t.Fatalf("after the run ended: %s, created %v", st, e.created())
	}
}

// TestHeldAgentRunIsNotRetractable: an implementation run held behind
// its task's live follow-up is no owner's message, so its hold does not
// offer the retract command.
func TestHeldAgentRunIsNotRetractable(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	h := &allHolds{}
	e.exec.Holds = h
	impl := e.implement(t, implementID, "claude-opus")
	fu := e.followUp(t, impl, implementID, 9001)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET state = 'done' WHERE target = $1`,
		string(action.KelosTask(route.KelosNamespace, fu)))
	e.kelos.Put(running(fu, "claude-opus", "gordon", "", kelos.PhaseRunning))
	e.perform(t)
	want := []notice.Hold{{Run: impl, Reason: notice.HoldTask, Holder: fu}}
	if !slices.Equal(h.got, want) {
		t.Fatalf("holds %+v, want %+v", h.got, want)
	}
}

// TestCancelledRunStillInKelosHolds: a run finished by a cancel while
// Kelos still runs its Task (not deleted yet) holds a new follow-up,
// which starts once that Task ends.
func TestCancelledRunStillInKelosHolds(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	impl := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	storetest.Exec(t, e.dbURL, `UPDATE runs SET state = 'finished' WHERE name = $1`, impl)
	fu := e.followUp(t, impl, implementID, 9001)
	e.perform(t)
	if st, _, msg := e.action(t, fu); st != store.ActionPending || msg != "task answered first by "+impl {
		t.Fatalf("follow-up %s %q, want held by the cancelled run's Task", st, msg)
	}
	e.kelos.SetPhase(impl, kelos.PhaseFailed)
	e.due(t)
	e.perform(t)
	if st, _, _ := e.action(t, fu); st != store.ActionDone || !slices.Equal(e.created(), []string{impl, fu}) {
		t.Fatalf("after its Task ended: %s, created %v", st, e.created())
	}
}
