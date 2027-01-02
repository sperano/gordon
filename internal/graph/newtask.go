package graph

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// newTaskModes are the schema's mode of each mode a new task may take.
var newTaskModes = map[string]TaskMode{event.NewTaskAsk: TaskModeAsk, event.NewTaskDo: TaskModeDo, event.NewTaskOps: TaskModeOps}

// newTaskModeOrder are the schema's modes a new task may take, in the
// order a refusal names them.
var newTaskModeOrder = []TaskMode{TaskModeAsk, TaskModeDo, TaskModeOps}

// router is the router whose NewTask resolves a new task's fields, the
// one the worker decides the create-task with.
func (r *Resolver) router() route.Router {
	return route.Router{Config: r.Routing, Choices: route.ResourceChoices{
		Cores: slices.Sorted(maps.Keys(r.Choices.Cores)), Memory: slices.Sorted(maps.Keys(r.Choices.Memory)),
	}}
}

// defaults are the settings of a configured project a new task falls
// back on, as the worker reads them: for a project without a settings
// row, the global auto-merge setting and the global implementation agent
// when it is a configured one.
func (r *Resolver) defaults(ctx context.Context, project string) (route.ProjectDefaults, error) {
	autoMerge, err := r.Store.AutoMergeDefault(ctx, project)
	if err != nil {
		return route.ProjectDefaults{}, err
	}
	d := route.ProjectDefaults{AutoMerge: autoMerge}
	p, err := r.Store.ProjectSettings(ctx, project)
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
		levels, err := r.Store.AgentDefaults(ctx, project)
		if err != nil {
			return route.ProjectDefaults{}, err
		}
		d.Agent = r.Routing.DefaultAgentOf("", levels.Global.Implementation)
		return d, nil
	case err != nil:
		return route.ProjectDefaults{}, err
	}
	d.Agent, d.Mode, d.Effort = p.DefaultAgent, string(p.DefaultMode), p.DefaultEffort
	return d, nil
}

// refusal is why the router refuses a new task in project, as the
// caller reads it.
func refusal(reason, project string, spec route.NewTaskSpec) string {
	switch reason {
	case route.ReasonNoDefaultAgent:
		return fmt.Sprintf("project %s has no default agent: name one", project)
	case route.ReasonUnknownAgent:
		return fmt.Sprintf("no agent %q", spec.Agent)
	case route.ReasonUnknownEffort:
		return fmt.Sprintf("agent %s does not take effort %q", spec.Agent, spec.Effort)
	case route.ReasonUnknownNewTaskCores:
		return fmt.Sprintf("no cores choice %q", spec.Cores)
	case route.ReasonUnknownNewTaskMemory:
		return fmt.Sprintf("no memory choice %q", spec.Memory)
	case route.ReasonUnknownAccount:
		return fmt.Sprintf("agent %s's runner has no account %q", spec.Agent, spec.Account)
	case route.ReasonAccountDisabled:
		return fmt.Sprintf("account %q is turned off in the settings", spec.Account)
	case route.ReasonAskOff:
		return fmt.Sprintf("project %s has no chat lane", project)
	case route.ReasonAutoMergeOff:
		return "auto-merge is not configured"
	case route.ReasonOpsNotCovered:
		return opsRefusal(project, spec.OpsTarget)
	}
	return reason
}

// efforts are the efforts the agent variant v takes: its runner's, but
// for the empty one (a runner that takes none lists only that).
func (r *Resolver) efforts(v profile.Variant) []string {
	out := []string{}
	for _, e := range r.Routing.Runners[v.Runner].Efforts {
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

// agents are every configured agent with its efforts and accounts (but
// those off), by name.
func (r *Resolver) agents(off []string) []NewTaskAgent {
	out := make([]NewTaskAgent, 0, len(r.Routing.Variants))
	for name, v := range r.Routing.Variants {
		out = append(out, NewTaskAgent{Name: name, Efforts: r.efforts(v), Accounts: r.variantAccounts(name, off)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// taskAgents are the agents a task of project may be set to: every
// configured agent, by name, none in a project the configuration does
// not name (the worker decides no command on its tasks).
func (r *Resolver) taskAgents(project string) []string {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return []string{}
	}
	out := make([]string, 0, len(r.Routing.Variants))
	for _, a := range r.agents(nil) {
		out = append(out, a.Name)
	}
	return out
}

// moveProjects are the projects a task of project may be moved to:
// every configured one but its own, sorted by name, none from a project
// the configuration does not name (the worker decides no command on its
// tasks).
func (r *Resolver) moveProjects(project string) []string {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return []string{}
	}
	out := slices.DeleteFunc(r.projectNames(), func(p string) bool { return p == project })
	sort.Strings(out)
	return out
}

// newTaskOptions are what a new task may take in each configured
// project: its defaults as the router resolves a task naming none, and
// the configured cores and memory choices, its defaults marked.
func (r *Resolver) newTaskOptions(ctx context.Context) ([]NewTaskProject, error) {
	off, err := r.offAccounts(ctx)
	if err != nil {
		return nil, err
	}
	agents := r.agents(off)
	out := make([]NewTaskProject, 0, len(r.Routing.Projects))
	for _, proj := range r.Routing.Projects {
		d, err := r.defaults(ctx, proj.Name)
		if err != nil {
			return nil, err
		}
		choices, err := r.projectChoices(ctx, proj.Name)
		if err != nil {
			return nil, err
		}
		cores, memory := choices.coreChoices(), choices.memoryChoices()
		spec, reason := r.router().NewTask(proj, d, event.CommandNewTask{})
		o := NewTaskProject{Project: proj.Name, DefaultMode: newTaskModes[spec.Mode], Modes: r.projectModes(proj),
			Agents: agents, DefaultAutoMerge: spec.AutoMergeLabel != "", Cores: cores, Memory: memory,
			OpsTargets: r.opsTargetsOf(proj.Name)}
		if reason == "" {
			o.DefaultAgent, o.DefaultEffort = optional(spec.Agent), optional(spec.Effort)
		}
		out = append(out, o)
	}
	return out, nil
}

// autoMergeOn reports a trusted auto-merge label and its creator
// configured: a new task may then take auto-merge, by default when its
// project's setting (else the global one) is on.
func (r *Resolver) autoMergeOn() bool {
	p := r.Routing.Policy
	return p.AutoMergeLabel != "" && p.AutoMergeLabelCreator != ""
}

// projectModes are the modes a new task may take in proj: OPS only
// when an ops target covers it.
func (r *Resolver) projectModes(proj profile.Project) []TaskMode {
	modes := []TaskMode{TaskModeDo}
	if proj.AskSession != nil {
		modes = append([]TaskMode{TaskModeAsk}, modes...)
	}
	if len(r.Routing.OpsTargetsOf(proj.Name)) > 0 {
		modes = append(modes, TaskModeOps)
	}
	return modes
}

// newTask is the command's new task of title, description and fields:
// its relations' tasks by Gordon id (ErrNoOtherTask for one that does
// not exist).
func (r *Resolver) newTask(ctx context.Context, title string, description *string, f *NewTaskFields) (*event.CommandNewTask, error) {
	nt := &event.CommandNewTask{Title: title}
	if description != nil {
		nt.Description = *description
	}
	if f == nil {
		return nt, nil
	}
	if isTrue(f.AskFirst) {
		askFirstText(nt)
	}
	if isTrue(f.PlanNow) {
		planNowText(nt)
	}
	nt.Agent, nt.Effort = deref(f.Agent), deref(f.Effort)
	nt.Cores, nt.Memory, nt.Account = deref(f.Cores), deref(f.Memory), deref(f.Account)
	nt.Local, nt.ManualSteps, nt.Send = isTrue(f.Local), isTrue(f.ManualSteps), isTrue(f.Send)
	nt.AutoMerge = f.AutoMerge
	if f.Priority != nil {
		nt.Priority = string(storePriority(*f.Priority))
	}
	if f.Mode != nil {
		if !slices.Contains(newTaskModeOrder, *f.Mode) {
			return nil, fmt.Errorf("%w: mode %s: a new task takes one of %v", ErrBadCommand, *f.Mode, newTaskModeOrder)
		}
		nt.Mode = modeName(*f.Mode)
	}
	nt.OpsTarget = opsTargetName(f.OpsTarget)
	if len(f.Relations) > event.MaxNewTaskRelations {
		return nil, fmt.Errorf("%w: a new task takes at most %d relations", ErrBadCommand, event.MaxNewTaskRelations)
	}
	for _, rel := range f.Relations {
		other, err := r.existingTaskID(ctx, rel.Other, ErrNoOtherTask)
		if err != nil {
			return nil, err
		}
		nt.Relations = append(nt.Relations, event.CommandRelation{Kind: relationKinds[rel.Kind], Other: other})
	}
	if f.BranchedFrom != nil {
		nt.BranchedFrom = int64(*f.BranchedFrom)
	}
	if len(f.Attachments) > event.MaxNewTaskAttachments {
		return nil, fmt.Errorf("%w: a new task takes at most %d attachments", ErrBadCommand, event.MaxNewTaskAttachments)
	}
	for _, id := range f.Attachments {
		nt.Attachments = append(nt.Attachments, int64(id))
	}
	return nt, nil
}

// askFirstText makes nt an ask-first task of its free text: a blank
// title the text's first line (event.AskFirstTitle), a blank description
// the title, so the description holds the text the first ask sends.
func askFirstText(nt *event.CommandNewTask) {
	nt.AskFirst = true
	if strings.TrimSpace(nt.Title) == "" {
		nt.Title = event.AskFirstTitle(nt.Description)
	}
	if strings.TrimSpace(nt.Description) == "" {
		nt.Description = nt.Title
	}
}

// planNowText makes nt a plan-now task of its free text, its title and
// description taken as askFirstText takes them.
func planNowText(nt *event.CommandNewTask) {
	askFirst := nt.AskFirst
	askFirstText(nt)
	nt.AskFirst, nt.PlanNow = askFirst, true
}

// checkUploads refuses a new task attached to an upload that is not
// stored, which the worker could not attach.
func (r *Resolver) checkUploads(ctx context.Context, nt *event.CommandNewTask) error {
	if len(nt.Attachments) == 0 {
		return nil
	}
	missing, err := r.Store.MissingUploads(ctx, nt.Attachments)
	if err != nil || len(missing) == 0 {
		return err
	}
	return fmt.Errorf("%w: no upload %d", ErrBadCommand, missing[0])
}

// errNotInThread refuses a branch from an entry its parent's thread
// does not hold.
var errNotInThread = fmt.Errorf("%w: branchedFrom is no entry of the parent's thread", ErrBadCommand)

// checkBranch refuses a task branched from an entry that is not in the
// thread of its parent (event.CommandNewTask.BranchParent), which the
// worker could not check: it records the branch in that thread.
func (r *Resolver) checkBranch(ctx context.Context, nt *event.CommandNewTask) error {
	if nt.BranchedFrom == 0 {
		return nil
	}
	task, err := r.Store.EntryTask(ctx, nt.BranchedFrom)
	switch {
	case errors.Is(err, store.ErrNoEntry):
		return errNotInThread
	case err != nil:
		return err
	case task != nt.BranchParent():
		return errNotInThread
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func isTrue(b *bool) bool { return b != nil && *b }

// createTask stores a create-task in project, which the routing
// configuration must name, once the command's shape and the router take
// its task: the worker decides it the same way from the settings it
// reads then.
func (r *Resolver) createTask(ctx context.Context, project, key, title string, description *string, f *NewTaskFields) (*CreateTaskReceipt, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	proj, ok := r.Routing.ProjectNamed(project)
	if !ok {
		return nil, ErrUnknownProject
	}
	nt, err := r.newTask(ctx, title, description, f)
	if err != nil {
		return nil, err
	}
	c := event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandCreateTask, Project: project, NewTask: nt}
	if err := c.Validate(); err != nil {
		return nil, badCommand(err)
	}
	if err := r.checkBranch(ctx, nt); err != nil {
		return nil, err
	}
	if err := r.checkUploads(ctx, nt); err != nil {
		return nil, err
	}
	d, err := r.defaults(ctx, project)
	if err != nil {
		return nil, err
	}
	if d.OffAccounts, err = r.offAccounts(ctx); err != nil {
		return nil, err
	}
	if spec, reason := r.router().NewTask(proj, d, *nt); reason != "" {
		return nil, fmt.Errorf("%w: %s", ErrBadCommand, refusal(reason, project, spec))
	}
	dup, err := r.accept(ctx, c)
	if err != nil {
		return nil, err
	}
	return &CreateTaskReceipt{Project: project, Command: string(c.Name), Duplicate: dup}, nil
}
