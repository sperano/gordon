package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/quickadd"
	"github.com/sperano/gordon/internal/store"
)

// chipKinds are the schema's kind of each parsed chip kind.
var chipKinds = map[quickadd.Kind]QuickAddChipKind{quickadd.KindProject: QuickAddChipKindProject,
	quickadd.KindAgent: QuickAddChipKindAgent, quickadd.KindMode: QuickAddChipKindMode,
	quickadd.KindFlag: QuickAddChipKindFlag, quickadd.KindEffort: QuickAddChipKindEffort,
	quickadd.KindCores: QuickAddChipKindCores, quickadd.KindMemory: QuickAddChipKindMemory,
	quickadd.KindRelation: QuickAddChipKindRelation}

// quickAddRelations are the schema's and the command's kind of each
// relation kind a line sets.
var quickAddRelations = map[string]RelationKind{quickadd.RelationParent: RelationKindParent,
	quickadd.RelationBlockedBy: RelationKindBlockedBy, quickadd.RelationRelated: RelationKindRelated}

// catalog is what a quick-add line is checked against: each configured
// project with the agent a task takes there by default, every agent's
// efforts, and whether auto-merge is configured.
func (r *Resolver) catalog(ctx context.Context) (quickadd.Catalog, error) {
	p := r.Routing.Policy
	cat := quickadd.Catalog{Agents: map[string][]string{}, AutoMerge: p.AutoMergeLabel != "" && p.AutoMergeLabelCreator != ""}
	for _, choice := range r.Choices.coreChoices() {
		cat.Cores = append(cat.Cores, choice.Name)
	}
	for _, choice := range r.Choices.memoryChoices() {
		cat.Memory = append(cat.Memory, choice.Name)
	}
	for name, v := range r.Routing.Variants {
		cat.Agents[name] = r.efforts(v)
	}
	for _, proj := range r.Routing.Projects {
		d, err := r.defaults(ctx, proj.Name)
		if err != nil {
			return quickadd.Catalog{}, err
		}
		spec, _ := r.router().NewTask(proj, d, event.CommandNewTask{})
		agent := spec.Agent
		if _, known := cat.Agents[agent]; !known {
			agent = ""
		}
		cat.Projects = append(cat.Projects, quickadd.Project{Name: proj.Name, Agent: agent, AskLane: proj.AskSession != nil})
	}
	return cat, nil
}

// parseQuickAdd parses line (project: the project of a line naming none)
// and answers it as createTask would take it: its relations' tasks read,
// its agent, mode and effort resolved as the router resolves them.
func (r *Resolver) parseQuickAdd(ctx context.Context, line string, project *string) (*QuickAdd, error) {
	cat, err := r.catalog(ctx)
	if err != nil {
		return nil, err
	}
	res := quickadd.Parse(line, deref(project), cat)
	out := &QuickAdd{Line: line, Title: res.Title, Project: optional(res.Project), Cores: optional(res.Cores), Memory: optional(res.Memory), Local: res.Local,
		ManualSteps: res.ManualSteps, AutoMerge: res.AutoMerge, Relations: []QuickAddRelation{}, Chips: make([]QuickAddChip, len(res.Chips)),
		Problems: append([]string{}, res.Problems...)}
	for i, c := range res.Chips {
		out.Chips[i] = QuickAddChip{Kind: chipKinds[c.Kind], Start: c.Start, End: c.End, Text: c.Text,
			Value: optional(c.Value), Error: optional(c.Error)}
	}
	if err := r.quickAddRelations(ctx, res, out); err != nil {
		return nil, err
	}
	if err := r.quickAddDefaults(ctx, res, out); err != nil {
		return nil, err
	}
	out.Ok = len(out.Problems) == 0 && !hasChipError(out.Chips)
	return out, nil
}

func hasChipError(chips []QuickAddChip) bool {
	for _, c := range chips {
		if c.Error != nil {
			return true
		}
	}
	return false
}

// quickAddRelations reads the task of each relation the line sets: its
// title is the chip's detail, and a task that does not exist the chip's
// error. Past event.MaxNewTaskRelations, a relation is one too many.
func (r *Resolver) quickAddRelations(ctx context.Context, res quickadd.Result, out *QuickAdd) error {
	for n, rel := range res.Relations {
		chip := &out.Chips[rel.Chip]
		if n >= event.MaxNewTaskRelations {
			chip.Value, chip.Error = nil, optional(fmt.Sprintf("a new task takes at most %d relations", event.MaxNewTaskRelations))
			continue
		}
		v, err := r.Store.TaskView(ctx, rel.Task)
		switch {
		case errors.Is(err, store.ErrNoTask):
			chip.Value, chip.Error = nil, optional(fmt.Sprintf("no task #%d", rel.Task))
			continue
		case err != nil:
			return err
		}
		chip.Detail = optional(v.Row.Title)
		out.Relations = append(out.Relations, QuickAddRelation{Kind: quickAddRelations[rel.Kind], Task: ID(rel.Task),
			Title: v.Row.Title})
	}
	return nil
}

// quickAddDefaults fills the agent, the mode and the effort of a line
// with a project as the router resolves the task; what the router
// refuses that no chip says already is a problem.
func (r *Resolver) quickAddDefaults(ctx context.Context, res quickadd.Result, out *QuickAdd) error {
	proj, ok := r.Routing.ProjectNamed(res.Project)
	if !ok {
		return nil
	}
	d, err := r.defaults(ctx, proj.Name)
	if err != nil {
		return err
	}
	spec, reason := r.router().NewTask(proj, d, event.CommandNewTask{Agent: res.Agent, Mode: quickAddMode(res.Mode), Effort: res.Effort,
		Cores: res.Cores, Memory: res.Memory,
		AutoMerge: res.AutoMerge})
	if reason != "" {
		out.Problems = append(out.Problems, refusal(reason, proj.Name, spec))
		return nil
	}
	mode := newTaskModes[spec.Mode]
	out.Agent, out.Mode, out.Effort = optional(spec.Agent), &mode, optional(spec.Effort)
	return nil
}

// quickAddMode is a quick-add line's mode as a create-task takes it:
// plan is stored as discuss.
func quickAddMode(m string) string {
	if m == quickadd.ModePlan {
		return storedPlan
	}
	return m
}

// modeName is a mode's stored name, as a create-task and the settings
// take it: ask, do, discuss for PLAN.
func modeName(m TaskMode) string {
	if m == TaskModePlan {
		return storedPlan
	}
	return strings.ReplaceAll(strings.ToLower(string(m)), "_", "-")
}
