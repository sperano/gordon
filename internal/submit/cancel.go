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
// whose Tasks it reads by name. Holding the admission lock, so no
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

// targets are the Tasks a cancel deletes: the task's live agent Tasks
// (live) and the live Task of each run the action names, which reaches a
// pull-request run (a follow-up, review or conflict run: it carries a
// role), by name and in name order.
func (c *Canceller) targets(ctx context.Context, task string, names []string) ([]kelos.Metadata, error) {
	out, err := c.live(ctx, task)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if name == "" || slices.ContainsFunc(out, func(m kelos.Metadata) bool { return m.Name == name }) {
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

// Execute cancels the runs the action names and deletes the live Tasks.
func (c *Canceller) Execute(ctx context.Context, a action.Action) error {
	task, err := c.task(a)
	if err != nil {
		return err
	}
	names := strings.Split(a.Detail, ",")
	return c.Store.WithAdmission(ctx, func(ctx context.Context) error {
		if _, err := c.Store.CancelRuns(ctx, names); err != nil {
			return err
		}
		live, err := c.targets(ctx, task, names)
		if err != nil {
			return refusedPermanent(err)
		}
		// By uid: a Task recreated under a listed name meanwhile is
		// refused (a Conflict, retried), never deleted unseen.
		for _, m := range live {
			if err := c.Kelos.Delete(ctx, m.Name, m.UID); err != nil {
				return refusedPermanent(err)
			}
		}
		return nil
	})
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
	applied := false
	err = c.Store.WithAdmission(ctx, func(ctx context.Context) error {
		if _, err := c.Store.CancelRuns(ctx, names); err != nil {
			return err
		}
		live, err := c.targets(ctx, task, names)
		applied = err == nil && len(live) == 0
		return err
	})
	return applied, err
}

// refusedPermanent dead-letters what the Kelos API refuses (RBAC): a
// retry cannot help.
func refusedPermanent(err error) error {
	if kelos.IsRefused(err) {
		return outcome.Permanent(err)
	}
	return err
}
