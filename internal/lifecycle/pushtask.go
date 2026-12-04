package lifecycle

import (
	"context"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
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

// pushPlan reads the project's tasks Gordon created for the rule: the
// commit's task, wherever it is, or an undone one of another commit.
func (e *Executor) pushPlan(ctx context.Context, a action.Action) (pushPlan, error) {
	rule, project, err := e.pushRule(a)
	if err != nil {
		return pushPlan{}, err
	}
	plan := pushPlan{rule: rule, project: project}
	for _, done := range []bool{false, true} {
		tasks, err := e.W.ProjectTasks(ctx, project, done)
		if err != nil {
			return pushPlan{}, err
		}
		for _, t := range tasks {
			m, ok := pushtask.Parse(t.Description)
			if !ok || m.Rule != rule.Name || t.CreatedBy.Username != e.Policy.VikunjaServiceUser {
				continue
			}
			if m.SHA == a.Detail {
				plan.task, plan.skip = t, false
				return plan, nil
			}
			plan.skip = plan.skip || !t.Done
		}
	}
	return plan, nil
}

// pushTaskApplied: an undone task of the rule exists for another commit,
// or the commit's task is done or carries its labels, its agent user and
// its card in Doing.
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

// pushTaskReady reports the commit's task done, or set up.
func (e *Executor) pushTaskReady(ctx context.Context, plan pushPlan) (bool, error) {
	t, err := e.W.Task(ctx, plan.task.ID)
	if err != nil || t.Done {
		return err == nil, err
	}
	for _, l := range plan.rule.Labels {
		if !hasLabel(t, l) {
			return false, nil
		}
	}
	if !e.agentAssigned(t, plan.rule.Agent) {
		return false, nil
	}
	return e.moveApplied(ctx, e.doingMove(t.ID))
}

// agentAssigned: the rule's agent or another agent user has the task.
func (e *Executor) agentAssigned(t Task, agent string) bool {
	return slices.ContainsFunc(t.Assignees, func(u User) bool {
		return u.Username == agent || slices.Contains(e.Agents, u.Username)
	})
}

// doingMove is the move of a task's card to Doing in every manual view.
func (e *Executor) doingMove(task int64) action.Action {
	return action.New(action.MoveBucket, action.VikunjaTask(task), e.Policy.DoingBucket)
}

// createPushTask creates the rule's task for the commit unless an undone
// one exists, then labels it, assigns its agent user and moves its card
// to Doing, where the router starts its run and claims it with the
// in-progress label as for any task. The labels and the user are looked
// up first, so a label Gordon cannot see creates nothing. The check and
// the create hold the project's lock: two actions never create two tasks.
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
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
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
		return e.setUpPushTask(ctx, plan.task.ID, rule, labels, user)
	})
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

// setUpPushTask adds the missing labels and the agent user, then moves
// the card to Doing; a task done meanwhile is left alone.
func (e *Executor) setUpPushTask(ctx context.Context, id int64, rule profile.PushTask, labels map[string]int64, user int64) error {
	t, err := e.W.Task(ctx, id)
	if err != nil || t.Done {
		return err
	}
	for _, title := range rule.Labels {
		if !hasLabel(t, title) {
			if err := e.W.AddLabel(ctx, id, labels[title]); err != nil {
				return err
			}
		}
	}
	if !e.agentAssigned(t, rule.Agent) {
		if err := e.W.Assign(ctx, id, user); err != nil {
			return err
		}
	}
	return e.move(ctx, e.doingMove(id))
}
