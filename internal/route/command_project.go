package route

import (
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Refusals of a create-task's typed fields (ReasonUnknownAgent,
// ReasonAskOff and ReasonAutoMergeOff are the others).
const (
	// ReasonNoDefaultAgent refuses a create-task naming no agent in a
	// project that has no default one.
	ReasonNoDefaultAgent = "no-default-agent"
	// ReasonUnknownEffort refuses an effort the task's agent does not take.
	ReasonUnknownEffort = "unknown-effort"
	// ReasonUnknownNewTaskCores and ReasonUnknownNewTaskMemory refuse
	// resource choice names absent from the trusted dispatch configuration.
	ReasonUnknownNewTaskCores  = "unknown-cores"
	ReasonUnknownNewTaskMemory = "unknown-memory"
)

// What a create-task does once its task is created (NewTaskSpec.Then).
const (
	// ThenStart queues the task's start: its run reads the description.
	ThenStart = "start"
	// ThenAsk queues the description as the task's first ask-lane message.
	ThenAsk = "ask"
	// ThenAskFirst queues the description as the task's first ask, under
	// event.AskFirstKey: the Session answers it or proposes a plan.
	ThenAskFirst = "ask-first"
	// ThenPlanNow queues the task's planning request, under
	// event.PlanNowKey, its text the description: the Session drafts the
	// task's plan, which only the owner approves.
	ThenPlanNow = "plan-now"
)

// ProjectDefaults are a project's settings a create-task falls back on
// (store.ProjectSettings): for a project without a settings row, empty
// but AutoMerge, which then follows the global setting.
type ProjectDefaults struct {
	Agent  string `json:"agent,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	// AutoMerge is the project's auto-merge setting, else the global one
	// (store.Store.AutoMergeDefault): a create-task that does not say
	// takes the trusted auto-merge label when it is on and the label is
	// configured.
	AutoMerge bool `json:"auto_merge,omitempty"`
	// OffAccounts are the accounts the global settings do not offer
	// (AccountSettings.OffAt): a create-task naming one is refused
	// (ReasonAccountDisabled).
	OffAccounts []string `json:"off_accounts,omitempty"`
}

// NewTaskRelation is a relation of a created task: the legacy relation
// kind and the other task's Gordon id.
type NewTaskRelation struct {
	Kind  string `json:"kind"`
	Other int64  `json:"other"`
}

// NewTaskRequestRelation is a created task's relation to the task an
// earlier create-task makes: the legacy relation kind, and that
// command's project (its configured id) and key, which name its task's
// create key.
type NewTaskRequestRelation struct {
	Kind    string `json:"kind"`
	Project int64  `json:"project"`
	Key     string `json:"key"`
}

// requestRelations are n's request relations, their projects by id; ok
// is false when one names a project that is not configured.
func (r Router) requestRelations(n event.CommandNewTask) (out []NewTaskRequestRelation, ok bool) {
	for _, rel := range n.RequestRelations {
		p, found := r.Config.ProjectNamed(rel.Project)
		if !found {
			return nil, false
		}
		out = append(out, NewTaskRequestRelation{Kind: rel.Kind.ActionKind(), Project: p.ID, Key: rel.Key})
	}
	return out, true
}

// NewTaskSpec is a create-task action's detail: the task as decided,
// every default resolved. A detail holding only a title and a
// description (a SubtaskSpec) is a task with no typed field.
type NewTaskSpec struct {
	Title string `json:"title"`
	// Description is the description rendered to HTML.
	Description string `json:"description"`
	// Project is the project's name, the task row's.
	Project string `json:"project,omitempty"`
	// Agent is the agent variant assigned to the task; Mode one of
	// event.NewTaskModes; Effort the task row's effort ("" for the
	// agent's own).
	Agent  string `json:"agent,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Priority is the task row's priority (event.TaskPriorities); ""
	// writes normal (store.CreateGordonTask).
	Priority string `json:"priority,omitempty"`
	Cores    string `json:"cores,omitempty"`
	Memory   string `json:"memory,omitempty"`
	// Account is the task row's subscription account choice, one its
	// agent's runner lists; "" for none.
	Account string `json:"account,omitempty"`
	// OpsTarget is an ops task's target (profile.OpsTargets), "" for
	// any other mode.
	OpsTarget string `json:"ops_target,omitempty"`
	// Labels are the labels the task carries, written to its
	// task_labels: its flags' and its origin's (ClusterTriageLabel).
	Labels []string `json:"labels,omitempty"`
	// AutoMergeLabel is the trusted auto-merge label (the policy's, as its
	// creator made it) the task carries from the start; "" for none.
	AutoMergeLabel string            `json:"auto_merge_label,omitempty"`
	Relations      []NewTaskRelation `json:"relations,omitempty"`
	// RequestRelations relate the task to the tasks earlier create-tasks
	// make: the executor creates it once each of them exists, and fails
	// it for good when one of them makes none.
	RequestRelations []NewTaskRequestRelation `json:"request_relations,omitempty"`
	// Then is what follows the creation: "", ThenStart, ThenAsk,
	// ThenAskFirst or ThenPlanNow, whose
	// message is Message (Markdown).
	Then    string `json:"then,omitempty"`
	Message string `json:"message,omitempty"`
	// Proposal marks an agent's subtask, recorded under the action's
	// value (agent_subtasks.key): the executor creates it only while it
	// is not rejected, links it before relating it to its parent, closes
	// it as won't do when the owner rejected it meanwhile, and makes it
	// wait for SiblingBlockers, the keys of the earlier subtasks of its
	// batch it is blocked by, each once linked (one rejected before
	// its creation is never created, and blocks nothing).
	Proposal        bool     `json:"proposal,omitempty"`
	SiblingBlockers []string `json:"sibling_blockers,omitempty"`
	// ParentProject is the project (its id) of the task a standalone
	// proposal (an ask's create_task, before it filed backlog tasks) is
	// related to, which its link requeues; 0 for a subtask, in its
	// parent's project.
	ParentProject int64 `json:"parent_project,omitempty"`
	// Branch is the parent (a task) whose thread a task branched
	// from a message is recorded in once created; 0 for any other task.
	Branch int64 `json:"branch,omitempty"`
	// Attachments are the uploads (their ids) the executor attaches to the
	// task once it is created, before its first message.
	Attachments []int64 `json:"attachments,omitempty"`
	// CopyAttachments are the existing attachments (their ids) the
	// executor copies into the task once it is created, before its first
	// message.
	CopyAttachments []int64 `json:"copy_attachments,omitempty"`
}

// NewTask resolves a create-task's task in proj against the trusted
// configuration: what the command leaves out takes d's default (the
// configuration's agent without one, auto-merge included). reason is why it is refused, ""
// for a task that can be created.
func (r Router) NewTask(proj profile.Project, d ProjectDefaults, n event.CommandNewTask) (spec NewTaskSpec, reason string) {
	var ok bool
	spec = NewTaskSpec{Title: n.Title, Description: notice.Markdown(n.Description), Project: proj.Name,
		Priority: n.Priority, Cores: n.Cores, Memory: n.Memory, Account: n.Account, OpsTarget: n.OpsTarget}
	spec.Mode = newTaskMode(proj, d, n)
	spec.Agent, spec.Effort = r.newTaskAgent(proj, d, n)
	variant, known := r.Config.Variants[spec.Agent]
	switch {
	case spec.Agent == "":
		return spec, ReasonNoDefaultAgent
	case !known:
		return spec, ReasonUnknownAgent
	case spec.Effort != "" && !slices.Contains(r.Config.Runners[variant.Runner].Efforts, spec.Effort):
		return spec, ReasonUnknownEffort
	case spec.Cores != "" && !slices.Contains(r.Choices.Cores, spec.Cores):
		return spec, ReasonUnknownNewTaskCores
	case spec.Memory != "" && !slices.Contains(r.Choices.Memory, spec.Memory):
		return spec, ReasonUnknownNewTaskMemory
	case spec.Account != "" && !r.accountListed(spec.Agent, spec.Account):
		return spec, ReasonUnknownAccount
	case spec.Account != "" && r.accountOff(spec.Agent, spec.Account, d.OffAccounts):
		return spec, ReasonAccountDisabled
	case (spec.Mode == event.NewTaskAsk || n.AskFirst || n.PlanNow) && proj.AskSession == nil:
		return spec, ReasonAskOff
	case spec.Mode == event.NewTaskOps && !slices.Contains(r.Config.OpsTargetsOf(proj.Name), profile.OpsTarget(n.OpsTarget)):
		return spec, ReasonOpsNotCovered
	case n.AutoMerge != nil && *n.AutoMerge && !r.autoMergeOn():
		return spec, ReasonAutoMergeOff
	}
	spec.Labels = r.newTaskLabels(spec.Mode, n)
	if newTaskAutoMerge(d, n) && r.autoMergeOn() {
		spec.AutoMergeLabel = r.Config.Policy.AutoMergeLabel
	}
	for _, rel := range n.Relations {
		spec.Relations = append(spec.Relations, NewTaskRelation{Kind: rel.Kind.ActionKind(), Other: rel.Other})
	}
	if spec.RequestRelations, ok = r.requestRelations(n); !ok {
		return spec, ReasonProjectNotConfigured
	}
	switch {
	case n.AskFirst:
		_, spec.Message = newTaskThen(event.NewTaskAsk, n)
		spec.Then = ThenAskFirst
	case n.PlanNow:
		_, spec.Message = newTaskThen(event.NewTaskAsk, n)
		spec.Then = ThenPlanNow
	case n.Send:
		spec.Then, spec.Message = newTaskThen(spec.Mode, n)
	}
	spec.Branch = n.BranchParent()
	spec.Attachments = n.Attachments
	spec.CopyAttachments = n.CopyAttachments
	return spec, ""
}

// newTaskAgent is the task's agent and effort: the command's, else the
// project's default agent, else its auto_assign_variant, else the
// configuration's default_variant; and, for the project's default agent
// only, its default effort: another agent's effort is its own.
func (r Router) newTaskAgent(proj profile.Project, d ProjectDefaults, n event.CommandNewTask) (agent, effort string) {
	fallback := d.Agent
	if fallback == "" {
		fallback = proj.AutoAssignVariant
	}
	if fallback == "" {
		fallback = r.Config.DefaultVariant
	}
	agent, effort = n.Agent, n.Effort
	if agent == "" {
		agent = fallback
	}
	if effort == "" && agent == d.Agent {
		effort = d.Effort
	}
	return agent, effort
}

// newTaskAutoMerge is whether the task takes the auto-merge label: the
// command's choice, else the project's setting. A default without a
// configured label gives none; only an explicit choice is refused then.
func newTaskAutoMerge(d ProjectDefaults, n event.CommandNewTask) bool {
	if n.AutoMerge != nil {
		return *n.AutoMerge
	}
	return d.AutoMerge
}

// newTaskMode is the task's mode: do for an ask-first or a plan-now task
// (its plan's subtasks and its own start are do), else the command's, else the
// project's default, else do; a default of ask in a project without an ask session
// is do, and so is a default of ops (no project setting takes it: a
// target is the owner's choice for each task).
func newTaskMode(proj profile.Project, d ProjectDefaults, n event.CommandNewTask) string {
	switch {
	case n.AskFirst, n.PlanNow:
		return event.NewTaskDo
	case n.Mode != "":
		return n.Mode
	case d.Mode == event.NewTaskAsk && proj.AskSession == nil, d.Mode == event.NewTaskOps,
		!slices.Contains(event.NewTaskModes, d.Mode):
		return event.NewTaskDo
	}
	return d.Mode
}

// newTaskLabels are the labels of a task of mode with n's flags and origin.
func (r Router) newTaskLabels(mode string, n event.CommandNewTask) []string {
	var labels []string
	if n.Local {
		labels = append(labels, LocalLabel)
	}
	if n.ManualSteps {
		labels = append(labels, ManualStepsLabel)
	}
	if l, ok := originLabels[n.Origin]; ok {
		labels = append(labels, l)
	}
	return labels
}

// newTaskThen is what a sent task's creation is followed by: in ask mode
// its description as an ask (its title without one), else its start.
func newTaskThen(mode string, n event.CommandNewTask) (then, message string) {
	if mode != event.NewTaskAsk {
		return ThenStart, ""
	}
	if n.Description != "" {
		return ThenAsk, n.Description
	}
	return ThenAsk, n.Title
}

// projectCommand routes a command on a project (event.CommandProject):
// a create-task, decided from the trusted configuration and the
// project's settings (no upstream read: the task does not exist yet).
// The created task's row is written by its action.
func (r Router) projectCommand(ev event.Event, st State, led Ledger) Decision {
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	c := *ev.Command
	proj, ok := r.Config.ProjectNamed(c.Project)
	if !ok {
		return Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	}
	if st.Defaults == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	fd := r.family(run.TaskCommand, proj.Name)
	spec, reason := r.NewTask(proj, *st.Defaults, *c.NewTask)
	if reason == "" && relatesArchived(*c.NewTask, led) {
		reason = ReasonTaskArchived
	}
	if reason != "" {
		fd.Outcome, fd.Reason = Reject, reason
		return Decision{Families: []FamilyDecision{fd}}
	}
	fd.Outcome, fd.Actions = Act, []action.Action{createTask(proj.ID, c.Key, spec)}
	return Decision{Families: []FamilyDecision{fd}}
}

// relatesArchived is whether a new task's relations name an archived
// task: a relation is on both tasks, and an archived one is
// read-only.
func relatesArchived(n event.CommandNewTask, led Ledger) bool {
	return slices.ContainsFunc(n.Relations, func(rel event.CommandRelation) bool { return led.TaskArchived(rel.Other) })
}

// createTask is the create-task action of the command under key in the
// project: its value is the key (the task's mark) and its detail
// the task as decided.
func createTask(project int64, key string, spec NewTaskSpec) action.Action {
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.CreateTask, action.TaskProject(project), key)
	a.Detail = string(detail)
	return a
}
