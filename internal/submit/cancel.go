package submit

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/tasklabel"
)

// CancelStore is the part of the store a cancellation uses.
type CancelStore interface {
	CancelRuns(ctx context.Context, names []string) ([]string, error)
	WithAdmission(ctx context.Context, fn func(context.Context) error) error
}

// Deleter deletes Kelos Tasks.
type Deleter interface {
	TaskAPI
	Delete(ctx context.Context, name, uid string) error
}

// Canceller stops a task's implementation, discuss and plan runs
// (action.CancelRun, drag_cancel.py), and the pull-request runs the
// action names (a follow-up, review or conflict run the task leads),
// whose Tasks it reads by name once the lock below is released. Holding the admission lock, so no
// submission is between its check and its create, it finishes Gordon's
// runs (a queued submission is never created) and deletes every live
// agent Task of the task, the limit reaper's restarts and a legacy
// spawner's included: Tasks labelled with the task and no role, named
// grdn-<Gordon id>-<project>-(impl|ops|aws-apply|ansible-apply|discuss|plan)-<...>
// (the label, which carries the Gordon id, ties it to the task), or as
// runs that already exist were: task-<Gordon id>-<project>-(...)-<...>,
// or a restart of a run stored without a Gordon id:
// notask-<task>-<project>-(...)-<...>.
type Canceller struct {
	Store CancelStore
	Kelos Deleter
}

func agentTaskName(task string) *regexp.Regexp {
	t := regexp.QuoteMeta(task)
	return regexp.MustCompile(`^(?:notask-` + t + `|(?:grdn|task)-[0-9]+)-.+-(?:impl|ops|aws-apply|ansible-apply|discuss|plan)-.+$`)
}

func (c *Canceller) task(a action.Action) (string, error) {
	id, ok := strings.CutPrefix(string(a.Target), action.TaskPrefix)
	if a.Kind != action.CancelRun || !ok || id == "" || strings.Contains(id, "/") {
		return "", outcome.Permanent(fmt.Errorf("malformed run cancellation: %s %s", a.Kind, a.Target))
	}
	return id, nil
}

// liveSelector selects a task's Tasks without a role.
func liveSelector(task string) string {
	return fmt.Sprintf("%s=%s,!%s", tasklabel.Name(tasklabel.Task), task, tasklabel.Name(tasklabel.Role))
}

// live lists the task's agent Tasks that have not finished, by name.
func (c *Canceller) live(ctx context.Context, task string) ([]kelos.Metadata, error) {
	tasks, err := c.Kelos.List(ctx, liveSelector(task))
	if err != nil {
		return nil, err
	}
	re := agentTaskName(task)
	var out []kelos.Metadata
	for _, t := range tasks {
		if re.MatchString(t.Metadata.Name) && !t.Finished() {
			out = append(out, t.Metadata)
		}
	}
	slices.SortFunc(out, func(a, b kelos.Metadata) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// named are the live Tasks of the runs the action names (names) that
// are not among the task's live agent Tasks (agents): a pull-request
// run's (a follow-up, review or conflict run: it carries a role, so live
// never lists it), read by name, in name order. A named run with no Task
// is skipped.
func (c *Canceller) named(ctx context.Context, names []string, agents []kelos.Metadata) ([]kelos.Metadata, error) {
	var out []kelos.Metadata
	for _, name := range names {
		if name == "" || slices.ContainsFunc(agents, func(m kelos.Metadata) bool { return m.Name == name }) {
			continue
		}
		t, _, err := c.Kelos.Get(ctx, name)
		if kelos.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !t.Finished() {
			out = append(out, t.Metadata)
		}
	}
	slices.SortFunc(out, func(a, b kelos.Metadata) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// remove deletes the Tasks by uid: a Task recreated under a listed name
// meanwhile is refused (a Conflict, retried), never deleted unseen.
func (c *Canceller) remove(ctx context.Context, tasks []kelos.Metadata) error {
	for _, m := range tasks {
		if err := c.Kelos.Delete(ctx, m.Name, m.UID); err != nil {
			return refusedPermanent(err)
		}
	}
	return nil
}

// admit finishes the runs the action names and lists the task's live
// agent Tasks under the admission lock, deleting them there when del is
// set.
func (c *Canceller) admit(ctx context.Context, task string, names []string, del bool) ([]kelos.Metadata, error) {
	var agents []kelos.Metadata
	err := c.Store.WithAdmission(ctx, func(ctx context.Context) error {
		if _, err := c.Store.CancelRuns(ctx, names); err != nil {
			return err
		}
		var err error
		if agents, err = c.live(ctx, task); err != nil || !del {
			return err
		}
		return c.remove(ctx, agents)
	})
	return agents, err
}

// Execute cancels the runs the action names and deletes the live Tasks.
// The named runs' Tasks are read and deleted once the admission lock is
// released, as the superseder's are: their runs are finished by then, so
// no submission creates one, and the lock is not held over a Kelos call
// per name.
func (c *Canceller) Execute(ctx context.Context, a action.Action) error {
	task, err := c.task(a)
	if err != nil {
		return err
	}
	names := strings.Split(a.Detail, ",")
	agents, err := c.admit(ctx, task, names, true)
	if err != nil {
		return refusedPermanent(err)
	}
	named, err := c.named(ctx, names, agents)
	if err != nil {
		return refusedPermanent(err)
	}
	return c.remove(ctx, named)
}

// Recover finishes the runs the action names, as Execute does, then
// reports the cancel applied once no live Task it deletes is left. Both
// hold the admission lock: a first attempt that failed before its store
// cancellation committed would otherwise be recovered with its queued
// submission still to create a Task.
func (c *Canceller) Recover(ctx context.Context, a action.Action) (bool, error) {
	task, err := c.task(a)
	if err != nil {
		return false, err
	}
	names := strings.Split(a.Detail, ",")
	agents, err := c.admit(ctx, task, names, false)
	if err != nil {
		return false, err
	}
	named, err := c.named(ctx, names, agents)
	return err == nil && len(agents) == 0 && len(named) == 0, err
}

// refusedPermanent dead-letters what the Kelos API refuses (RBAC): a
// retry cannot help.
func refusedPermanent(err error) error {
	if kelos.IsRefused(err) {
		return outcome.Permanent(err)
	}
	return err
}
