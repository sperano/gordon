package lifecycle

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/worker"
)

// placement is where a move-bucket action still has to put the task: the
// manual Kanban views that have a bucket of the title the task is not in.
type placement struct {
	project int64
	moves   [][2]int64 // view, bucket
	// found is false when no manual view has a bucket of the title.
	found bool
	// stale is a move the task no longer wants (skipMove).
	stale bool
}

// skipMove reports a move that would resurrect stale work: any move into
// Doing once the task is done.
func (e *Executor) skipMove(t Task, a action.Action) bool {
	return a.Value == e.Policy.DoingBucket && t.Done
}

func (e *Executor) placement(ctx context.Context, a action.Action) (placement, error) {
	id, err := taskTarget(a)
	if err != nil {
		return placement{}, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return placement{}, err
	}
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		// A Gordon-only task has no Kanban card: its status is its place.
		return placement{project: t.ProjectID, stale: true}, err
	}
	views, err := e.W.Views(ctx, t.ProjectID)
	if err != nil {
		return placement{}, err
	}
	p := placement{project: t.ProjectID, stale: e.skipMove(t, a)}
	if p.stale {
		return p, nil
	}
	for _, v := range views {
		if !v.Manual() {
			continue
		}
		buckets, err := e.W.Buckets(ctx, t.ProjectID, v.ID)
		if err != nil {
			return placement{}, err
		}
		i := slices.IndexFunc(buckets, func(b Bucket) bool { return b.Title == a.Value })
		if i < 0 {
			continue
		}
		p.found = true
		if !slices.ContainsFunc(t.Buckets, func(b Bucket) bool { return b.ViewID == v.ID && b.ID == buckets[i].ID }) {
			p.moves = append(p.moves, [2]int64{v.ID, buckets[i].ID})
		}
	}
	return p, nil
}

func (e *Executor) moveApplied(ctx context.Context, a action.Action) (bool, error) {
	p, err := e.placement(ctx, a)
	return err == nil && (p.stale || p.found && len(p.moves) == 0), err
}

// move puts the task in the bucket of that title in every manual Kanban
// view of its project (wait_for_blockers.move_to_bucket), unless the
// move went stale (skipMove).
func (e *Executor) move(ctx context.Context, a action.Action) error {
	p, err := e.placement(ctx, a)
	if err != nil || p.stale {
		return err
	}
	if !p.found {
		return worker.Permanent(fmt.Errorf("no manual Kanban view has a bucket titled %q", a.Value))
	}
	id, _ := taskTarget(a)
	for _, m := range p.moves {
		if err := e.W.Move(ctx, p.project, m[0], m[1], id); err != nil {
			return err
		}
	}
	return nil
}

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

func (e *Executor) assign(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		return e.gordonAgent(ctx, id, a.Value, only, err)
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return err
	}
	user, err := e.projectUser(ctx, t, a.Value)
	if err != nil {
		return err
	}
	return e.W.Assign(ctx, id, user)
}

// projectUser is the id of the Vikunja user username with access to t's
// project; a permanent failure when there is none.
func (e *Executor) projectUser(ctx context.Context, t Task, username string) (int64, error) {
	user, ok, err := e.W.ProjectUser(ctx, t.ProjectID, username)
	switch {
	case err != nil:
		return 0, err
	case !ok:
		return 0, worker.Permanent(fmt.Errorf("no Vikunja user %q with access to task %d's project", username, t.ID))
	}
	return user, nil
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
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		return e.gordonAgent(ctx, id, a.Value, only, err)
	}
	user, ok := e.AutoAssignUsers[project]
	if !ok {
		return worker.Permanent(fmt.Errorf("no cached auto-assign user for project %d", project))
	}
	return e.W.Assign(ctx, id, user)
}

// syncPlan is what makes the target carry exactly the source's label of
// the title created by the trusted creator (subtask_chain.sync_label):
// the ids to remove and the id to add (0 for none).
type syncPlan struct {
	target int64
	remove []int64
	add    int64
}

func (e *Executor) syncPlan(ctx context.Context, a action.Action) (syncPlan, error) {
	id, err := taskTarget(a)
	if err != nil {
		return syncPlan{}, err
	}
	src, err := strconv.ParseInt(a.Detail, 10, 64)
	if err != nil {
		return syncPlan{}, worker.Permanent(fmt.Errorf("sync-label source %q: %w", a.Detail, err))
	}
	source, err := e.task(ctx, src)
	if err != nil {
		return syncPlan{}, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return syncPlan{}, err
	}
	want, err := e.trustedOn(ctx, source, a.Value)
	if err != nil {
		return syncPlan{}, err
	}
	plan, has := syncPlan{target: id}, false
	for _, l := range t.Labels {
		switch {
		case l.Title != a.Value:
		case l.ID == want:
			has = true
		default:
			plan.remove = append(plan.remove, l.ID)
		}
	}
	if want != 0 && !has {
		plan.add = want
	}
	return plan, nil
}

func (e *Executor) syncApplied(ctx context.Context, a action.Action) (bool, error) {
	if only, err := e.gordonOnly(ctx, mustTask(a)); err != nil || only {
		if err != nil {
			return false, err
		}
		want, has, err := e.gordonSyncState(ctx, a)
		if err != nil || want != has {
			return false, err
		}
		return e.autoMergeSynced(ctx, mustTask(a), a.Value)
	}
	p, err := e.syncPlan(ctx, a)
	return err == nil && len(p.remove) == 0 && p.add == 0, err
}

func (e *Executor) sync(ctx context.Context, a action.Action) error {
	if only, err := e.gordonOnly(ctx, mustTask(a)); err != nil || only {
		return e.syncGordon(ctx, a, only, err)
	}
	p, err := e.syncPlan(ctx, a)
	if err != nil {
		return err
	}
	for _, id := range p.remove {
		if err := e.W.RemoveLabel(ctx, p.target, id); err != nil {
			return err
		}
	}
	if p.add != 0 {
		return e.W.AddLabel(ctx, p.target, p.add)
	}
	return nil
}

func emoji(value string) string {
	if e, ok := reactionEmoji[value]; ok {
		return e
	}
	return value
}

func (e *Executor) commentTarget(a action.Action) (int64, error) {
	kind, id, err := target(a)
	if err == nil && kind != "comment" {
		err = worker.Permanent(fmt.Errorf("react needs a comment target: %s", a.Target))
	}
	return id, err
}

// reactApplied: Gordon's user already left the reaction.
func (e *Executor) reactApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := e.commentTarget(a)
	if err != nil {
		return false, err
	}
	rs, err := e.W.Reactions(ctx, id)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(rs[emoji(a.Value)], func(u User) bool { return u.Username == e.Policy.VikunjaServiceUser }), nil
}

func (e *Executor) react(ctx context.Context, a action.Action) error {
	id, _ := e.commentTarget(a)
	return e.W.React(ctx, id, emoji(a.Value))
}

// trustedOn is the Vikunja id of the label titled title t carries as the
// trusted auto-merge creator made it, 0 for none. A Gordon-only t's
// label has no Vikunja id: the trusted label of that title's is looked up.
func (e *Executor) trustedOn(ctx context.Context, t Task, title string) (int64, error) {
	for _, l := range t.Labels {
		if l.Title != title || l.CreatedBy.Username != e.Policy.AutoMergeLabelCreator {
			continue
		}
		if l.ID != 0 {
			return l.ID, nil
		}
		return e.trustedLabelID(ctx, title)
	}
	return 0, nil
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

// syncGordon makes the Gordon-only target of a sync-label carry its label
// as the trusted creator made it exactly when its source does, and its
// auto-merge flag follow it. err is the Gordon-only check's.
func (e *Executor) syncGordon(ctx context.Context, a action.Action, only bool, err error) error {
	if err != nil || !only {
		return err
	}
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

// gordonAgent makes agent the Gordon-only task id's agent. err is the
// Gordon-only check's.
func (e *Executor) gordonAgent(ctx context.Context, id int64, agent string, only bool, err error) error {
	if err != nil || !only {
		return err
	}
	return e.Gordon.SetGordonAgent(ctx, id, agent)
}
