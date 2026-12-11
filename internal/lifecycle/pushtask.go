package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// pushPlan is what a create-push-task action still has to do.
type pushPlan struct {
	rule    profile.PushTask
	project int64
	// task is the rule's task for the commit (0: not created yet).
	task int64
	// skip is an undone task of the rule for another commit: it syncs
	// from the branch when it runs, so no other is created.
	skip bool
}

// PushCreateKey is the create key of the task a push-trigger rule
// creates for a commit.
func PushCreateKey(rule, sha string) string {
	return store.CreateKey(store.CreatePushTask, rule+"/"+sha)
}

// PushTaskRows finds the tasks a push-trigger rule created
// (store.Store.PushRuleTask).
type PushTaskRows interface {
	PushRuleTask(ctx context.Context, project, markPrefix string, closed bool) (key int64, description string,
		ok bool, err error)
}

// pushRule is the configured rule of the action, in the target project.
func (e *Executor) pushRule(a action.Action) (profile.PushTask, int64, error) {
	kind, project, err := target(a)
	if err != nil {
		return profile.PushTask{}, 0, err
	}
	rule, ok := profile.Config{PushTasks: e.PushTasks}.PushTaskNamed(a.Value)
	switch {
	case kind != "project":
		return profile.PushTask{}, 0, worker.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	case !ok:
		return profile.PushTask{}, 0, worker.Permanent(fmt.Errorf("no push task rule %q", a.Value))
	case rule.ProjectID != project:
		return profile.PushTask{}, 0, worker.Permanent(fmt.Errorf("push task rule %q creates in project %d, not %d",
			rule.Name, rule.ProjectID, project))
	}
	return rule, project, nil
}

// pushPlan reads the rule's newest task in Gordon's tasks: the undone
// one, else the done one. When it is the commit's task, that is the
// plan's task; an undone one of another commit is the dedupe.
func (e *Executor) pushPlan(ctx context.Context, a action.Action) (pushPlan, error) {
	rule, project, err := e.pushRule(a)
	if err != nil {
		return pushPlan{}, err
	}
	if e.PushRows == nil {
		return pushPlan{}, worker.Permanent(errNoPushRows)
	}
	plan := pushPlan{rule: rule, project: project}
	prefix := pushtask.MarkText(rule.Name, "")
	for _, closed := range []bool{false, true} {
		key, desc, ok, err := e.PushRows.PushRuleTask(ctx, e.projectName(project), prefix, closed)
		if err != nil {
			return pushPlan{}, err
		}
		m, parsed := pushtask.Parse(desc)
		switch {
		case !ok || !parsed || m.Rule != rule.Name:
			continue
		case m.SHA == a.Detail:
			plan.task = key
		case !closed:
			plan.skip = true
		}
		return plan, nil
	}
	return plan, nil
}

// errNoPushRows is a create-push-task with no task rows to find its
// rule's tasks in.
var errNoPushRows = errors.New("no push task rows")

// pushTaskApplied: an undone task of the rule exists for another commit,
// or the commit's task is done, started, or has its start command
// queued.
func (e *Executor) pushTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	plan, err := e.pushPlan(ctx, a)
	switch {
	case err != nil:
		return false, err
	case plan.skip:
		return true, nil
	case plan.task == 0:
		return false, nil
	}
	if idle, err := e.pushTaskIdle(ctx, plan.task); err != nil || !idle {
		return err == nil, err
	}
	return e.startQueued(ctx, plan.task, plan.rule)
}

// pushTaskIdle reports the push task neither done nor started: its start
// command is still to queue.
func (e *Executor) pushTaskIdle(ctx context.Context, id int64) (bool, error) {
	t, err := e.task(ctx, id)
	if err != nil || t.Done {
		return false, err
	}
	started, err := e.started(ctx, id)
	return !started, err
}

// startedStatuses are the row statuses of a task whose run started.
var startedStatuses = []store.TaskStatus{store.StatusRunning, store.StatusReview, store.StatusReadyToMerge,
	store.StatusWaitingOnYou}

// started: the task's run has started (its row says so), so its setup is
// over and the task is its agent's.
func (e *Executor) started(ctx context.Context, task int64) (bool, error) {
	status, err := e.rowStatus(ctx, task)
	return slices.Contains(startedStatuses, status), err
}

// pushStartKey is the idempotency key of a push task's start command:
// one per task (the command's delivery key names the task).
const pushStartKey = event.SyntheticKeyPrefix + "push-task"

// errNoStarts is a push task set up with no start command queue.
var errNoStarts = errors.New("no start command queue")

// pushStart is the start command of the push task id, with the rule's
// agent.
func pushStart(id int64, rule profile.PushTask) (store.Delivery, error) {
	return store.StartCommand(event.Command{Key: pushStartKey, Task: id, Name: event.CommandStart, Agent: rule.Agent})
}

// startQueued reports the push task id's start command queued.
func (e *Executor) startQueued(ctx context.Context, id int64, rule profile.PushTask) (bool, error) {
	d, err := pushStart(id, rule)
	switch {
	case err != nil:
		return false, worker.Permanent(err)
	case e.Starts == nil:
		return false, worker.Permanent(errNoStarts)
	}
	return e.Starts.Queued(ctx, d.DeliveryKey)
}

// startPushTask queues the start command of the push task id, which the
// router decides as any start: the card is not moved.
func (e *Executor) startPushTask(ctx context.Context, id int64, rule profile.PushTask) error {
	d, err := pushStart(id, rule)
	switch {
	case err != nil:
		return worker.Permanent(err)
	case e.Starts == nil:
		return worker.Permanent(errNoStarts)
	}
	_, err = e.Starts.Enqueue(ctx, []store.Delivery{d})
	return err
}

// createPushTask creates the rule's task for the commit in Gordon,
// labelled and assigned to the rule's agent, unless an undone one exists,
// then queues its start command, which the router decides as any start.
// Only the check and the create hold the project's lock (two actions
// never create two tasks; the create key keeps a retry from creating a
// second one for the commit); a task done or started meanwhile is left
// alone.
func (e *Executor) createPushTask(ctx context.Context, a action.Action) error {
	rule, project, err := e.pushRule(a)
	if err != nil {
		return err
	}
	if err := e.requireGordon(); err != nil {
		return err
	}
	id, err := e.ensurePushTask(ctx, a, rule, project)
	if err != nil || id == 0 {
		return err
	}
	if idle, err := e.pushTaskIdle(ctx, id); err != nil || !idle {
		return err
	}
	return e.startPushTask(ctx, id, rule)
}

// ensurePushTask finds or creates the commit's task under the project's
// lock: 0 when an undone task of the rule for another commit exists.
func (e *Executor) ensurePushTask(ctx context.Context, a action.Action, rule profile.PushTask, project int64) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	var id int64
	err := e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		plan, err := e.pushPlan(ctx, a)
		if err != nil || plan.skip {
			return err
		}
		if id = plan.task; id == 0 {
			id, _, err = e.Gordon.CreateGordonTask(ctx, e.newPushTask(rule, project, a.Detail))
		}
		return err
	})
	return id, err
}

// newPushTask is the Gordon-only task rule creates for commit sha in
// project: its title and description (with its mark), its labels and
// its agent.
func (e *Executor) newPushTask(rule profile.PushTask, project int64, sha string) store.NewGordonTask {
	t := store.NewGordonTask{CreateKey: PushCreateKey(rule.Name, sha), Row: store.TaskRow{Project: e.projectName(project),
		Title: pushtask.Title(rule, sha), Mode: store.ModeDo, Agent: rule.Agent,
		Local: slices.Contains(rule.Labels, route.LocalLabel), ManualSteps: slices.Contains(rule.Labels, route.ManualStepsLabel),
		Description: store.FillDescription(pushtask.Description(rule, sha))}}
	for _, l := range rule.Labels {
		t.Labels = append(t.Labels, store.TaskLabel{Title: l, CreatedBy: e.Policy.VikunjaServiceUser})
	}
	return t
}
