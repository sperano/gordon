package lifecycle

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/worker"
)

// assignApplied: the task already has the user or another agent user
// (wait_for_blockers.assign_agent).
func (e *Executor) assignApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(t.Assignees, func(u User) bool {
		return u.Username == a.Value || slices.Contains(e.Agents, u.Username)
	}), nil
}

// assign makes the user the task's agent.
func (e *Executor) assign(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	return e.Gordon.SetGordonAgent(ctx, id, a.Value)
}

func (e *Executor) assignIfUnassignedApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	project, err := strconv.ParseInt(a.Detail, 10, 64)
	if err != nil || project <= 0 {
		return false, worker.Permanent(fmt.Errorf("assign-if-unassigned project %q", a.Detail))
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return false, err
	}
	return !e.autoAssignable(t, project), nil
}

func (e *Executor) autoAssignable(t Task, project int64) bool {
	p := e.Policy
	return t.ProjectID == project && len(t.Assignees) == 0 &&
		!hasLabel(t, p.NoAgentLabel) && !hasLabel(t, p.ChainLabel) && !hasLabel(t, p.DiscussLabel)
}

func (e *Executor) assignIfUnassigned(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	project, _ := strconv.ParseInt(a.Detail, 10, 64)
	t, err := e.task(ctx, id)
	if err != nil || !e.autoAssignable(t, project) {
		return err
	}
	return e.Gordon.SetGordonAgent(ctx, id, a.Value)
}

// syncApplied: the target of a sync-label carries its label as the
// trusted creator made it exactly when its source does, its auto-merge
// flag synced (subtask_chain.sync_label).
func (e *Executor) syncApplied(ctx context.Context, a action.Action) (bool, error) {
	if _, err := taskTarget(a); err != nil {
		return false, err
	}
	want, has, err := e.gordonSyncState(ctx, a)
	if err != nil || want != has {
		return false, err
	}
	return e.autoMergeSynced(ctx, mustTask(a), a.Value)
}

func (e *Executor) sync(ctx context.Context, a action.Action) error {
	want, has, err := e.gordonSyncState(ctx, a)
	id := mustTask(a)
	switch {
	case err != nil:
		return err
	case want == has:
		return e.syncAutoMerge(ctx, id, a.Value)
	}
	if err := e.putLabel(ctx, id, a.Value, "", false); err != nil {
		return err
	}
	if !want {
		return nil
	}
	return e.putLabel(ctx, id, a.Value, e.Policy.AutoMergeLabelCreator, true)
}

// mustTask is the task of an action whose target its applied check
// parsed already.
func mustTask(a action.Action) int64 {
	id, _ := taskTarget(a)
	return id
}

// gordonSyncState reads whether a sync-label's source carries its label
// as the trusted creator made it (want) and whether its Gordon-only
// target does (has).
func (e *Executor) gordonSyncState(ctx context.Context, a action.Action) (want, has bool, err error) {
	src, err := strconv.ParseInt(a.Detail, 10, 64)
	if err != nil {
		return false, false, worker.Permanent(fmt.Errorf("sync-label source %q: %w", a.Detail, err))
	}
	source, err := e.task(ctx, src)
	if err != nil {
		return false, false, err
	}
	t, err := e.task(ctx, mustTask(a))
	if err != nil {
		return false, false, err
	}
	creator := e.Policy.AutoMergeLabelCreator
	return hasLabelBy(source, a.Value, creator), hasLabelBy(t, a.Value, creator), nil
}
