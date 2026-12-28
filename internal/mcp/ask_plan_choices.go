package mcp

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// planChoiceSet is one runnable's choices of a plan (the task's, or a
// child's), named field in a refusal ("task", "children[1]").
type planChoiceSet struct {
	field                     string
	agent, effort, cores, mem string
}

// choiceSets are the choices of a's task, or of each of its children.
func (a proposePlanArgs) choiceSets() []planChoiceSet {
	if a.Task != nil {
		return []planChoiceSet{{"task", a.Task.Agent, a.Task.Effort, a.Task.Cores, a.Task.Memory}}
	}
	out := make([]planChoiceSet, len(a.Children))
	for i, c := range a.Children {
		out[i] = planChoiceSet{childField(i), c.Agent, c.Effort, c.Cores, c.Memory}
	}
	return out
}

func childField(i int) string { return fmt.Sprintf("children[%d]", i) }

// checkPlanChoices refuses a choice the trusted configuration does not
// list, never replacing it: an agent must be a configured variant, an
// effort one its runner accepts (the project's default agent's when none
// is named; refused when the project has none), cores and memory a
// configured choice. "" is the inherited default, always accepted.
func (s *Server) checkPlanChoices(ctx context.Context, project string, sets []planChoiceSet) *toolError {
	given := slices.ContainsFunc(sets, func(c planChoiceSet) bool {
		return c.agent != "" || c.effort != "" || c.cores != "" || c.mem != ""
	})
	if !given {
		return nil
	}
	r := s.reads.Roster
	if r == nil {
		return fail(ResultUnavailable, errPlanUnavailRos)
	}
	for _, c := range sets {
		if err := s.checkPlanSet(ctx, r, project, c); err != nil {
			return err
		}
	}
	return nil
}

// checkPlanSet checks one set of choices against r.
func (s *Server) checkPlanSet(ctx context.Context, r *Roster, project string, c planChoiceSet) *toolError {
	agent := c.agent
	if agent != "" {
		if _, ok := r.Routing.Variants[agent]; !ok {
			return invalid("%s.agent %q is not a configured agent (list_agents)", c.field, agent)
		}
	}
	if c.effort != "" {
		if err := s.checkPlanEffort(ctx, r, project, c, agent); err != nil {
			return err
		}
	}
	if _, ok := r.Cores[c.cores]; c.cores != "" && !ok {
		return invalid("%s.cores %q is not a configured cores choice (list_agents)", c.field, c.cores)
	}
	if _, ok := r.Memory[c.mem]; c.mem != "" && !ok {
		return invalid("%s.memory %q is not a configured memory choice (list_agents)", c.field, c.mem)
	}
	return nil
}

// checkPlanEffort checks c's effort against the runner of agent, the
// project's default agent when agent is "".
func (s *Server) checkPlanEffort(ctx context.Context, r *Roster, project string, c planChoiceSet, agent string) *toolError {
	whose := "agent " + agent
	if agent == "" {
		var terr *toolError
		if agent, terr = s.defaultPlanAgent(ctx, r, project); terr != nil {
			return terr
		}
		if agent == "" {
			return invalid("%s.effort needs an agent: the project has no default agent (list_agents)", c.field)
		}
		whose = "the default agent " + agent
	}
	v, ok := r.Routing.Variants[agent]
	if !ok || !slices.Contains(r.Routing.Runners[v.Runner].Efforts, c.effort) {
		return invalid("%s.effort %q is not accepted by %s's runner (list_agents)", c.field, c.effort, whose)
	}
	return nil
}

// defaultPlanAgent is the agent a task of project takes when none is
// named, as list_agents' default_agent: the project settings' default
// agent, else the global implementation agent when it is a configured
// one, else the project's auto_assign_variant, else the routing
// default_variant; "" for none.
func (s *Server) defaultPlanAgent(ctx context.Context, r *Roster, project string) (string, *toolError) {
	var levels store.AgentDefaultLevels
	if r.Settings != nil {
		var err error
		if levels, err = r.Settings.AgentDefaults(ctx, project); err != nil {
			return "", s.unavailable("agent defaults", err)
		}
	}
	var auto string
	if p, ok := r.Routing.ProjectNamed(project); ok {
		auto = p.AutoAssignVariant
	}
	return cmp.Or(r.Routing.DefaultAgentOf(levels.Project.Implementation, levels.Global.Implementation), auto,
		r.Routing.DefaultVariant), nil
}
