package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// newTaskKey is the idempotency key of a created task's first message
// (event.NewTaskStartKey).
const newTaskKey = event.NewTaskStartKey

// errNoFirstQueue is a create-task sent at once with no command queue.
var errNoFirstQueue = errors.New("no first message queue")

// newTaskPlan is what a create-task action names: the project,
// the task as decided and the create key that finds it again.
type newTaskPlan struct {
	project int64
	spec    route.NewTaskSpec
	key     string
}

// parentProject is the project of the task the plan's proposal belongs
// to, which its link requeues: a standalone task's parent may be in
// another project; a subtask's is its own.
func (p newTaskPlan) parentProject() int64 {
	if p.spec.ParentProject != 0 {
		return p.spec.ParentProject
	}
	return p.project
}

// NewTaskCreateKey is the create key of the task a create-task action in
// project (its configured id) with command key key creates.
func NewTaskCreateKey(project int64, key string) string {
	return store.CreateKey(store.CreateTask, fmt.Sprintf("%d/%s", project, key))
}

// newTaskOf is the plan of a create-task action: its project, its task
// (route.NewTaskSpec) and its create key.
func newTaskOf(a action.Action) (newTaskPlan, error) {
	kind, project, err := target(a)
	if err == nil && kind != targetProject {
		err = outcome.Permanent(fmt.Errorf("%s needs a project target: %s", a.Kind, a.Target))
	}
	if err != nil {
		return newTaskPlan{}, err
	}
	var spec route.NewTaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || strings.TrimSpace(spec.Title) == "" || a.Value == "" {
		return newTaskPlan{}, outcome.Permanent(fmt.Errorf("%s needs a key and a titled task: %q", a.Kind, a.Detail))
	}
	return newTaskPlan{project: project, spec: spec, key: NewTaskCreateKey(project, a.Value)}, nil
}

// newTaskApplied: Gordon holds the task, and it is closed or set up as
// decided: linked to its proposal, related as its spec says, its
// attachments copied, its branch recorded in its parent's thread and its
// first message queued.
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
	if err := e.requireGordon(); err != nil {
		return false, err
	}
	id, ok, err := e.Gordon.GordonTaskByCreateKey(ctx, p.key)
	if err != nil || !ok {
		return false, err
	}
	if linked, err := e.proposalLinked(ctx, p, a.Value, id); err != nil || !linked {
		return false, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return false, err
	}
	rels, all, err := e.madeRequestRelations(ctx, p.spec)
	if err != nil || !all {
		return false, err
	}
	p.spec.Relations = append(p.spec.Relations, rels...)
	if !t.Done && !relatedAsSpec(t, p.spec) {
		return false, nil
	}
	if stored, err := e.uploadsStored(ctx, id, p.spec); err != nil || !stored {
		return false, err
	}
	if recorded, err := e.branchRecorded(ctx, a, p.spec); err != nil || !recorded || t.Done {
		return recorded, err
	}
	return e.firstMessageQueued(ctx, id, p.spec)
}

// relatedAsSpec reports t related to each of the spec's tasks as it says.
func relatedAsSpec(t Task, spec route.NewTaskSpec) bool {
	for _, r := range spec.Relations {
		if !related(t, r) {
			return false
		}
	}
	return true
}

// related reports t related to r's other task as r's kind says.
func related(t Task, r route.NewTaskRelation) bool {
	for _, o := range t.RelatedTasks[r.Kind] {
		if o.ID == r.Other {
			return true
		}
	}
	return false
}

// firstMessage is the command a sent task's creation queues: its start,
// its ask, an ask-first task's first ask (event.AskFirstKey), or a
// plan-now task's planning request (event.PlanNowKey); ok is false for a
// task saved for later.
func firstMessage(id int64, spec route.NewTaskSpec) (d store.Delivery, ok bool, err error) {
	c := event.Command{Key: newTaskKey, Task: id}
	switch spec.Then {
	case "":
		return store.Delivery{}, false, nil
	case route.ThenStart:
		c.Name, c.Agent = event.CommandStart, spec.Agent
	case route.ThenAsk:
		c.Name, c.Text = event.CommandAsk, spec.Message
	case route.ThenAskFirst:
		c.Key, c.Name, c.Text = event.AskFirstKey, event.CommandAsk, spec.Message
	case route.ThenPlanNow:
		c.Key, c.Name, c.Text = event.PlanNowKey, event.CommandPlanNow, spec.Message
	default:
		return store.Delivery{}, false, fmt.Errorf("create-task then %q", spec.Then)
	}
	d, err = store.NewTaskCommand(c, spec.Then == route.ThenAsk && spec.Description == "")
	return d, err == nil, err
}

// firstMessageQueued reports the task's first message queued, or none
// to queue.
func (e *Executor) firstMessageQueued(ctx context.Context, id int64, spec route.NewTaskSpec) (bool, error) {
	d, ok, err := firstMessage(id, spec)
	switch {
	case err != nil:
		return false, outcome.Permanent(err)
	case !ok:
		return true, nil
	case e.Starts == nil:
		return false, outcome.Permanent(errNoFirstQueue)
	}
	return e.Starts.Queued(ctx, d.DeliveryKey)
}

// newGordonTask is the Gordon-only task the plan creates: its row's
// fields (the project's name from the configuration when the spec names
// none), its labels (the trusted auto-merge label as its creator made
// it, and the row's auto-merge flag with it), no relation yet.
func (e *Executor) newGordonTask(p newTaskPlan) store.NewGordonTask {
	spec := p.spec
	project := spec.Project
	if project == "" {
		project = e.projectName(p.project)
	}
	t := store.NewGordonTask{CreateKey: p.key, Row: store.TaskRow{Project: project, Title: spec.Title,
		Mode: store.TaskMode(spec.Mode), OpsTarget: spec.OpsTarget, Agent: spec.Agent, Effort: spec.Effort,
		Priority: store.TaskPriority(spec.Priority), Cores: spec.Cores, Memory: spec.Memory,
		Account: spec.Account, Local: slices.Contains(spec.Labels, route.LocalLabel),
		ManualSteps: slices.Contains(spec.Labels, route.ManualStepsLabel),
		Description: store.FillDescription(spec.Description)}}
	for _, l := range spec.Labels {
		t.Labels = append(t.Labels, store.TaskLabel{Title: l, CreatedBy: e.Policy.ServiceUser})
	}
	if spec.AutoMergeLabel != "" {
		t.Labels = append(t.Labels, store.TaskLabel{Title: spec.AutoMergeLabel, CreatedBy: e.Policy.AutoMergeLabelCreator})
		t.Row.AutoMerge = true
	}
	return t
}

// createNewTask creates the task in Gordon unless its create key names
// one already (a retry), then sets it up: linked to its proposal before
// any relation names it a subtask, so whatever schedules its parent knows
// it for an agent's proposal (one the owner rejected meanwhile is closed
// as won't do, and nothing more is set up), related as its spec says,
// its attachments copied, its branch recorded in its parent's thread and
// its first message queued. Every step reads before it writes, so a
// retry repeats none; a task done meanwhile is still linked and recorded
// in its parent's thread, but neither related nor sent its first message.
func (e *Executor) createNewTask(ctx context.Context, a action.Action) error {
	p, err := e.newTaskPlanOf(ctx, a)
	if err != nil || p == nil {
		return err
	}
	if err := e.requireGordon(); err != nil {
		return err
	}
	if err := e.relationsExist(ctx, p.spec); err != nil {
		return err
	}
	id, _, err := e.Gordon.CreateGordonTask(ctx, e.newGordonTask(*p))
	if err != nil {
		return err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return err
	}
	if p.spec.Proposal && !t.Done {
		if closed, err := e.linkProposal(ctx, p.parentProject(), a.Value, t); err != nil || closed {
			return err
		}
	} else if p.spec.Proposal {
		if _, err := e.Proposals.LinkProposal(ctx, a.Value, t.ID, p.parentProject()); err != nil {
			return fmt.Errorf("linking agent subtask %s: %w", a.Value, err)
		}
	}
	if !t.Done {
		if err := e.relateNewTask(ctx, t, p.spec); err != nil {
			return err
		}
	}
	return e.recordNewTask(ctx, a, t, p.spec)
}

// relationsExist checks each task the spec relates the new one to exists
// before anything is created: one that does not fails for good.
func (e *Executor) relationsExist(ctx context.Context, spec route.NewTaskSpec) error {
	for _, r := range spec.Relations {
		if _, err := e.task(ctx, r.Other); err != nil {
			return err // a 404 is permanent
		}
	}
	return nil
}

// relateNewTask adds the spec's relations t lacks, in Gordon.
func (e *Executor) relateNewTask(ctx context.Context, t Task, spec route.NewTaskSpec) error {
	for _, r := range spec.Relations {
		if related(t, r) {
			continue
		}
		if _, err := e.Gordon.SetTaskRelation(ctx, t.ID, r.Kind, r.Other, false); err != nil {
			return err
		}
	}
	return nil
}

// recordNewTask copies the created task's attachments into Gordon's
// store and records it in its parent's thread, then queues its first
// message unless it is done: the run it starts finds the attachments. An
// upload that cannot be copied for good (gone, another task's) still
// leaves the task recorded in its parent's thread, so it stays known,
// but sends no first message: its run would miss the file.
func (e *Executor) recordNewTask(ctx context.Context, a action.Action, t Task, spec route.NewTaskSpec) error {
	storeErr := e.storeUploads(ctx, t.ID, spec)
	if storeErr != nil && !outcome.IsPermanent(storeErr) {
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
// subtask's plan relates it to the siblings it waits for, and every
// plan to the tasks of the earlier create-tasks it relates to, once
// they exist (requestRelations).
func (e *Executor) newTaskPlanOf(ctx context.Context, a action.Action) (*newTaskPlan, error) {
	p, err := newTaskOf(a)
	if err != nil {
		return &p, err
	}
	if p.spec.Proposal {
		if skip, err := e.proposalSkipped(ctx, a.Value); err != nil || skip {
			return nil, err
		}
		rels, err := e.siblingRelations(ctx, p.spec)
		if err != nil {
			return &p, err
		}
		p.spec.Relations = append(p.spec.Relations, rels...)
	}
	rels, err := e.requestRelations(ctx, p.spec)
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

// queueFirstMessage queues the task's first message, which the router
// decides as any command, unless there is none or it is queued already.
func (e *Executor) queueFirstMessage(ctx context.Context, id int64, spec route.NewTaskSpec) error {
	d, ok, err := firstMessage(id, spec)
	switch {
	case err != nil:
		return outcome.Permanent(err)
	case !ok:
		return nil
	case e.Starts == nil:
		return outcome.Permanent(errNoFirstQueue)
	}
	_, err = e.Starts.Enqueue(ctx, []store.Delivery{d})
	return err
}

// projectName is the name of the configured project of id
// project, "" when none is.
func (e *Executor) projectName(project int64) string {
	for _, p := range e.Projects {
		if p.ID == project {
			return p.Name
		}
	}
	return ""
}
