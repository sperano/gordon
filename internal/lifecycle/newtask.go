package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// taskMarkPrefix starts a created task's mark: gordon:task=<project>/<key>,
// the last line of its description, as a subtask's.
const taskMarkPrefix = "gordon:task="

// TaskMark is the mark of the task a create-task action in project with
// command key key creates.
func TaskMark(project int64, key string) string {
	return fmt.Sprintf("%s%d/%s", taskMarkPrefix, project, key)
}

// NewTaskRows writes the row of a task a create-task created
// (store.Store.StampNewTask).
type NewTaskRows interface {
	StampNewTask(ctx context.Context, r store.TaskRow) error
}

// newTaskKey is the idempotency key of a created task's first message:
// one per task (the command's delivery key names the task).
const newTaskKey = event.SyntheticKeyPrefix + "new-task"

// Create-task setups with a piece of the executor missing.
var (
	errNoNewTaskRows = errors.New("no task row writer")
	errNoFirstQueue  = errors.New("no first message queue")
)

// newTaskPlan is what a create-task action names: the Vikunja project,
// the task as decided and how it is found again.
type newTaskPlan struct {
	project int64
	spec    route.NewTaskSpec
	sub     subtaskPlan
}

// newTaskOf is the plan of a create-task action: its project, its task
// (route.NewTaskSpec) and a subtask's plan with no parent, marked with
// TaskMark.
func newTaskOf(a action.Action) (newTaskPlan, error) {
	kind, project, err := target(a)
	if err == nil && kind != "project" {
		err = worker.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	}
	if err != nil {
		return newTaskPlan{}, err
	}
	var spec route.NewTaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || strings.TrimSpace(spec.Title) == "" || a.Value == "" {
		return newTaskPlan{}, worker.Permanent(fmt.Errorf("%s needs a key and a titled task: %q", a.Kind, a.Detail))
	}
	sub := subtaskPlan{spec: route.SubtaskSpec{Title: spec.Title, Description: spec.Description},
		mark: TaskMark(project, a.Value)}
	return newTaskPlan{project: project, spec: spec, sub: sub}, nil
}

// newTaskApplied: Gordon's user created the task, marked, in the
// project, and it is done, started, or set up as decided: its labels,
// its agent, its relations, its row's stamp, its attachments (copied
// into Gordon's store, never Vikunja), its branch recorded in its
// parent's thread and its first message queued.
func (e *Executor) newTaskApplied(ctx context.Context, a action.Action) (bool, error) {
	p, err := newTaskOf(a)
	if err != nil {
		return false, err
	}
	if p.spec.Proposal {
		if skip, err := e.proposalSkipped(ctx, a.Value); err != nil || skip {
			return skip, err
		}
	}
	id, err := e.findSubtask(ctx, p.project, p.sub)
	if err != nil || id == 0 {
		return false, err
	}
	t, err := e.W.Task(ctx, id)
	if err != nil {
		return false, err
	}
	if linked, err := e.proposalLinked(ctx, p, a.Value, id); err != nil || !linked {
		return false, err
	}
	if !t.Done && !vikunjaSetUp(t, p.spec, e.Policy.AutoMergeLabelCreator) {
		return false, nil
	}
	if stamped, err := e.newTaskStamped(ctx, t.ID, p.spec); err != nil || !stamped {
		return false, err
	}
	if stored, err := e.uploadsStored(ctx, t.ID, p.spec); err != nil || !stored {
		return false, err
	}
	if recorded, err := e.branchRecorded(ctx, a, p.spec); err != nil || !recorded || t.Done {
		return recorded, err
	}
	return e.firstMessageQueued(ctx, t.ID, p.spec)
}

// vikunjaSetUp reports t carrying the spec's labels (its auto-merge
// label as creator made it), agent and relations.
func vikunjaSetUp(t Task, spec route.NewTaskSpec, creator string) bool {
	if slices.ContainsFunc(spec.Labels, func(l string) bool { return !hasLabel(t, l) }) {
		return false
	}
	if spec.AutoMergeLabel != "" && !hasLabelBy(t, spec.AutoMergeLabel, creator) {
		return false
	}
	if spec.Agent != "" && !agentAssigned(t, spec.Agent) {
		return false
	}
	return !slices.ContainsFunc(spec.Relations, func(r route.NewTaskRelation) bool { return !related(t, r) })
}

// related reports t related to r's other task as r's kind says.
func related(t Task, r route.NewTaskRelation) bool {
	return slices.ContainsFunc(t.RelatedTasks[r.Kind], func(o Related) bool { return o.ID == r.Other })
}

// newTaskStamped reports the task's row carrying what only the stamp
// writes: the spec's effort and, for an ask task, its mode. A spec
// without a project (a task with no typed field) has no stamp; a
// started task's row is its run's, not checked.
func (e *Executor) newTaskStamped(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	if spec.Project == "" {
		return true, nil
	}
	if e.Tasks == nil {
		return false, worker.Permanent(errNoNewTaskRows)
	}
	_, row, err := e.Tasks.TaskByVikunjaID(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("reading the task row: %w", err)
	case slices.Contains(startedStatuses, row.Status):
		return true, nil
	}
	return row.Effort == spec.Effort && (spec.Mode != event.NewTaskAsk || row.Mode == store.ModeAsk), nil
}

// firstMessage is the command a sent task's creation queues: its start,
// or its ask; ok is false for a task saved for later.
func firstMessage(id int64, spec route.NewTaskSpec) (d store.Delivery, ok bool, err error) {
	c := event.Command{Key: newTaskKey, Task: id}
	switch spec.Then {
	case "":
		return store.Delivery{}, false, nil
	case route.ThenStart:
		c.Name, c.Agent = event.CommandStart, spec.Agent
	case route.ThenAsk:
		c.Name, c.Text = event.CommandAsk, spec.Message
	default:
		return store.Delivery{}, false, fmt.Errorf("create-task then %q", spec.Then)
	}
	d, err = store.NewTaskCommand(c)
	return d, err == nil, err
}

// firstMessageQueued reports the task's first message queued, or none
// to queue.
func (e *Executor) firstMessageQueued(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	d, ok, err := firstMessage(id, spec)
	switch {
	case err != nil:
		return false, worker.Permanent(err)
	case !ok:
		return true, nil
	case e.Starts == nil:
		return false, worker.Permanent(errNoFirstQueue)
	}
	return e.Starts.Queued(ctx, d.DeliveryKey)
}

// newTaskRefs are the Vikunja ids a create-task's setup needs: its
// labels', its trusted auto-merge label's (0 without one) and its agent
// user's (0 without an agent).
type newTaskRefs struct {
	labels    map[string]int64
	autoMerge int64
	user      int64
}

// newTaskRefs looks up what the task's setup needs before anything is
// created: a label or an agent user Gordon cannot see, or a related task
// that does not exist, creates nothing.
func (e *Executor) newTaskRefs(ctx context.Context, p newTaskPlan) (newTaskRefs, error) {
	refs := newTaskRefs{labels: map[string]int64{}}
	for _, title := range p.spec.Labels {
		id, err := e.labelID(ctx, title)
		if err != nil {
			return refs, err
		}
		refs.labels[title] = id
	}
	if p.spec.AutoMergeLabel != "" {
		id, err := e.trustedLabelID(ctx, p.spec.AutoMergeLabel)
		if err != nil {
			return refs, err
		}
		refs.autoMerge = id
	}
	if p.spec.Agent != "" {
		user, ok, err := e.W.ProjectUser(ctx, p.project, p.spec.Agent)
		switch {
		case err != nil:
			return refs, err
		case !ok:
			return refs, worker.Permanent(fmt.Errorf("no Vikunja user %q with access to project %d", p.spec.Agent, p.project))
		}
		refs.user = user
	}
	for _, r := range p.spec.Relations {
		if _, err := e.W.Task(ctx, r.Other); err != nil {
			return refs, err // a 404 is permanent
		}
	}
	return refs, nil
}

// createNewTask finds or creates the task under the project's lock (two
// attempts never create two), assigned to its agent, then sets it up:
// its labels, its relations, its row's stamp, its attachments, its
// branch in its parent's thread and its first message.
// Every step reads before it writes, so a retry repeats none; a task
// done meanwhile (between a failed attempt and its retry) is still
// linked to its proposal, stamped and recorded in its parent's thread,
// but neither set up in Vikunja nor sent its first message.
func (e *Executor) createNewTask(ctx context.Context, a action.Action) error {
	p, err := e.newTaskPlanOf(ctx, a)
	if err != nil || p == nil {
		return err
	}
	refs, err := e.newTaskRefs(ctx, *p)
	if err != nil {
		return err
	}
	id, err := e.ensureNewTask(ctx, a, *p, refs.user)
	if err != nil {
		return err
	}
	t, err := e.W.Task(ctx, id)
	if err != nil {
		return err
	}
	if p.spec.Proposal && !t.Done {
		if closed, err := e.linkProposal(ctx, p.project, a.Value, t); err != nil || closed {
			return err
		}
	} else if p.spec.Proposal {
		if _, err := e.Proposals.LinkProposal(ctx, a.Value, t.ID, p.project); err != nil {
			return fmt.Errorf("linking agent subtask %s: %w", a.Value, err)
		}
	}
	if !t.Done {
		if err := e.setUpNewTask(ctx, t, p.spec, refs); err != nil {
			return err
		}
	}
	return e.recordNewTask(ctx, a, t, p.spec)
}

// recordNewTask stamps the created task's row, copies its attachments
// into Gordon's store and records it in its parent's thread, then queues
// its first message unless it is done: the run it starts finds the
// attachments. An upload that cannot be copied for good (gone, another
// task's) still leaves the task recorded in its parent's thread, so it
// stays known, but sends no first message: its run would miss the file.
func (e *Executor) recordNewTask(ctx context.Context, a action.Action, t Task, spec route.NewTaskSpec) error {
	if err := e.stampNewTask(ctx, t.ID, spec); err != nil {
		return err
	}
	storeErr := e.storeUploads(ctx, t.ID, spec)
	if storeErr != nil && !worker.IsPermanent(storeErr) {
		return storeErr
	}
	if err := e.recordBranch(ctx, a, t.ID, spec); err != nil {
		return err
	}
	if storeErr != nil || t.Done {
		return storeErr
	}
	return e.queueFirstMessage(ctx, t.ID, spec)
}

// newTaskPlanOf is the action's plan, nil for an agent's subtask the
// owner rejected before it was created (nothing to do); an agent's
// subtask's plan relates it to the siblings it waits for.
func (e *Executor) newTaskPlanOf(ctx context.Context, a action.Action) (*newTaskPlan, error) {
	p, err := newTaskOf(a)
	if err != nil || !p.spec.Proposal {
		return &p, err
	}
	if skip, err := e.proposalSkipped(ctx, a.Value); err != nil || skip {
		return nil, err
	}
	rels, err := e.siblingRelations(ctx, p.spec)
	p.spec.Relations = append(p.spec.Relations, rels...)
	return &p, err
}

// proposalLinked reports an agent's subtask linked to the task id
// found, or a task that is no agent's subtask.
func (e *Executor) proposalLinked(ctx context.Context, p newTaskPlan, key string, id int64) (bool, error) {
	if !p.spec.Proposal {
		return true, nil
	}
	link, err := e.Proposals.Proposal(ctx, key)
	return err == nil && link.Subtask == id, err
}

// ensureNewTask finds or creates the plan's task, assigned to user (0:
// to nobody), under the project's lock.
func (e *Executor) ensureNewTask(ctx context.Context, a action.Action, p newTaskPlan, user int64) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	var id int64
	err := e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		var err error
		if id, err = e.findSubtask(ctx, p.project, p.sub); err != nil || id != 0 {
			return err
		}
		t, err := e.W.CreateTask(ctx, p.project, p.spec.Title, p.sub.description(), user)
		id = t.ID
		return err
	})
	return id, err
}

// setUpNewTask adds what the fresh task t lacks of the spec: its labels,
// its auto-merge label, its agent user (a create that dropped it) and its
// relations.
func (e *Executor) setUpNewTask(ctx context.Context, t Task, spec route.NewTaskSpec, refs newTaskRefs) error {
	for _, title := range spec.Labels {
		if !hasLabel(t, title) {
			if err := e.W.AddLabel(ctx, t.ID, refs.labels[title]); err != nil {
				return err
			}
		}
	}
	if spec.AutoMergeLabel != "" && !hasLabelBy(t, spec.AutoMergeLabel, e.Policy.AutoMergeLabelCreator) {
		if err := e.W.AddLabel(ctx, t.ID, refs.autoMerge); err != nil {
			return err
		}
	}
	if spec.Agent != "" && !agentAssigned(t, spec.Agent) {
		if err := e.W.Assign(ctx, t.ID, refs.user); err != nil {
			return err
		}
	}
	for _, r := range spec.Relations {
		if !related(t, r) {
			if err := e.W.AddRelation(ctx, t.ID, r.Other, r.Kind); err != nil {
				return err
			}
		}
	}
	return nil
}

// stampNewTask writes the task's row unless it already carries the
// stamp (or the spec has none).
func (e *Executor) stampNewTask(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	if stamped, err := e.newTaskStamped(ctx, id, spec); err != nil || stamped {
		return err
	}
	if e.NewTasks == nil {
		return worker.Permanent(errNoNewTaskRows)
	}
	return e.NewTasks.StampNewTask(ctx, store.TaskRow{VikunjaID: id, Project: spec.Project, Title: spec.Title,
		Mode: store.TaskMode(spec.Mode), Agent: spec.Agent, Effort: spec.Effort, Cores: spec.Cores, Memory: spec.Memory,
		Local:       slices.Contains(spec.Labels, route.LocalLabel),
		ManualSteps: slices.Contains(spec.Labels, route.ManualStepsLabel),
		Description: store.FillDescription(spec.Description)})
}

// queueFirstMessage queues the task's first message, which the router
// decides as any command, unless there is none or it is queued already.
func (e *Executor) queueFirstMessage(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	d, ok, err := firstMessage(id, spec)
	switch {
	case err != nil:
		return worker.Permanent(err)
	case !ok:
		return nil
	case e.Starts == nil:
		return worker.Permanent(errNoFirstQueue)
	}
	_, err = e.Starts.Enqueue(ctx, []store.Delivery{d})
	return err
}
