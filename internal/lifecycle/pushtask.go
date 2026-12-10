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
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// LabelMissing is told about a push task's label Gordon's Vikunja user
// cannot see: the task is not created until the owner fixes it.
type LabelMissing func(rule, label string)

// pushPlan is what a create-push-task action still has to do.
type pushPlan struct {
	rule    profile.PushTask
	project int64
	// task is the rule's task for the commit (0: not created yet).
	task Task
	// skip is an undone task of the rule for another commit: it syncs
	// from the branch when it runs, so no other is created.
	skip bool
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

// pushPlan reads the rule's newest task Gordon created in the project:
// the undone one, else the done one. When it is the commit's task, that
// is the plan's task; an undone one of another commit is the dedupe. A
// rule without a task among the done listing's first maxSearchPages
// pages has none for the commit: an older one would be for a commit the
// branch has long moved past.
func (e *Executor) pushPlan(ctx context.Context, a action.Action) (pushPlan, error) {
	rule, project, err := e.pushRule(a)
	if err != nil {
		return pushPlan{}, err
	}
	plan := pushPlan{rule: rule, project: project}
	for _, done := range []bool{false, true} {
		var found Task
		var mark pushtask.Mark
		err := e.W.ProjectTasks(ctx, project, done, func(t Task) bool {
			m, ok := pushtask.Parse(t.Description)
			if !ok || m.Rule != rule.Name || t.CreatedBy.Username != e.Policy.VikunjaServiceUser {
				return false
			}
			found, mark = t, m
			return true
		})
		switch {
		case done && errors.Is(err, ErrTaskPages):
		case err != nil:
			return pushPlan{}, err
		}
		switch {
		case found.ID == 0:
			continue
		case mark.SHA == a.Detail:
			plan.task = found
		case !done:
			plan.skip = true
		}
		return plan, nil
	}
	return plan, nil
}

// pushTaskApplied: an undone task of the rule exists for another commit,
// or the commit's task is done, started, or carries its labels, only its
// agent user and its start command queued.
func (e *Executor) pushTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	plan, err := e.pushPlan(ctx, a)
	switch {
	case err != nil:
		return false, err
	case plan.skip:
		return true, nil
	case plan.task.ID == 0:
		return false, nil
	}
	return e.pushTaskReady(ctx, plan)
}

// pushTaskReady reports the commit's task done, started, or set up with
// its start command queued.
func (e *Executor) pushTaskReady(ctx context.Context, plan pushPlan) (bool, error) {
	t, err := e.W.Task(ctx, plan.task.ID)
	if err != nil || t.Done {
		return err == nil, err
	}
	if started, err := e.started(ctx, t.ID); err != nil || started {
		return started, err
	}
	for _, l := range plan.rule.Labels {
		if !hasLabel(t, l) {
			return false, nil
		}
	}
	if !agentAssigned(t, plan.rule.Agent) || len(e.otherAgents(t, plan.rule.Agent)) > 0 {
		return false, nil
	}
	return e.startQueued(ctx, t.ID, plan.rule)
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

// agentAssigned: the rule's agent user has the task.
func agentAssigned(t Task, agent string) bool {
	return slices.ContainsFunc(t.Assignees, func(u User) bool { return u.Username == agent })
}

// otherAgents are the agent users on the task besides the rule's (one a
// project's auto-assignment added): with two agents the task would not
// start.
func (e *Executor) otherAgents(t Task, agent string) []User {
	var out []User
	for _, u := range t.Assignees {
		if u.Username != agent && slices.Contains(e.Agents, u.Username) {
			out = append(out, u)
		}
	}
	return out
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

// createPushTask creates the rule's task for the commit unless an undone
// one exists, then labels it, assigns its agent user and queues its start
// command, which the router decides as any start. The labels and the user are looked
// up first, so a label Gordon cannot see creates nothing. Only the check
// and the create hold the project's lock (two actions never create two
// tasks); the setup after it is idempotent.
func (e *Executor) createPushTask(ctx context.Context, a action.Action) error {
	rule, project, err := e.pushRule(a)
	if err != nil {
		return err
	}
	labels, err := e.pushLabels(ctx, rule)
	if err != nil {
		return err
	}
	user, ok, err := e.W.ProjectUser(ctx, project, rule.Agent)
	switch {
	case err != nil:
		return err
	case !ok:
		return worker.Permanent(fmt.Errorf("no Vikunja user %q with access to project %d", rule.Agent, project))
	}
	id, err := e.ensurePushTask(ctx, a, rule, project, user)
	if err != nil || id == 0 {
		return err
	}
	return e.setUpPushTask(ctx, id, rule, labels, user)
}

// ensurePushTask finds or creates the commit's task under the project's
// lock: 0 when an undone task of the rule for another commit exists.
func (e *Executor) ensurePushTask(ctx context.Context, a action.Action, rule profile.PushTask, project, user int64) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	var id int64
	err := e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		plan, err := e.pushPlan(ctx, a)
		if err != nil || plan.skip {
			return err
		}
		if plan.task.ID == 0 {
			if plan.task, err = e.W.CreateTask(ctx, project, pushtask.Title(rule, a.Detail),
				pushtask.Description(rule, a.Detail), user); err != nil {
				return err
			}
		}
		id = plan.task.ID
		return nil
	})
	return id, err
}

// pushLabels are the ids of the rule's labels; one Gordon's user cannot
// see is reported to LabelMissing and refuses the action.
func (e *Executor) pushLabels(ctx context.Context, rule profile.PushTask) (map[string]int64, error) {
	out := map[string]int64{}
	for _, title := range rule.Labels {
		id, ok, err := e.W.LabelID(ctx, title)
		switch {
		case err != nil:
			return nil, err
		case !ok:
			if e.LabelMissing != nil {
				e.LabelMissing(rule.Name, title)
			}
			return nil, worker.Permanent(fmt.Errorf("push task rule %q: no label titled %q visible to Gordon", rule.Name, title))
		}
		out[title] = id
	}
	return out, nil
}

// setUpPushTask adds the missing labels and the agent user, takes any
// other agent user off, then queues the task's start command; a task
// done or started meanwhile is left alone.
func (e *Executor) setUpPushTask(ctx context.Context, id int64, rule profile.PushTask, labels map[string]int64, user int64) error {
	t, err := e.W.Task(ctx, id)
	if err != nil || t.Done {
		return err
	}
	if started, err := e.started(ctx, id); err != nil || started {
		return err
	}
	for _, title := range rule.Labels {
		if !hasLabel(t, title) {
			if err := e.W.AddLabel(ctx, id, labels[title]); err != nil {
				return err
			}
		}
	}
	if !agentAssigned(t, rule.Agent) {
		if err := e.W.Assign(ctx, id, user); err != nil {
			return err
		}
	}
	for _, u := range e.otherAgents(t, rule.Agent) {
		if err := e.W.Unassign(ctx, id, u.ID); err != nil {
			return err
		}
	}
	return e.startPushTask(ctx, id, rule)
}
