package route

import (
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// planTaskChoices resolves a one-task plan's choices on t at its
// approval: the owner's (over, the approve-plan's own), else the
// revision's, else t's own (its one agent, its stored effort, its row's
// cores and memory), else the defaults (planDefaults). A choice the
// trusted configuration does not list, the owner's, the revision's or
// t's, is refused, never replaced by a default.
func (r Router) planTaskChoices(want PlanChoices, over *event.CommandPlanChoices, t event.Task, st State) (PlanChoices, refusal) {
	got := overridden(want, over)
	if agents := r.agents(t); got.Agent == "" && len(agents) == 1 {
		got.Agent = agents[0]
	}
	if got.Effort == "" {
		got.Effort = t.Effort
	}
	row := *st.TaskResources
	if got.Cores == "" {
		got.Cores = row.Cores
	}
	if got.Memory == "" {
		got.Memory = row.Memory
	}
	proj, _ := r.Config.Project(t.ProjectID)
	got, reason := r.planDefaults(got, proj, *st.Defaults, row)
	if reason.reason == "" && !r.runsAccount(got.Agent, t.Account) {
		reason = refusal{Reject, ReasonUnknownAccount}
	}
	return got, reason
}

// overridden is want with each choice over gives in its place.
func overridden(want PlanChoices, over *event.CommandPlanChoices) PlanChoices {
	if over == nil {
		return want
	}
	for _, c := range []struct {
		to   *string
		from string
	}{
		{&want.Agent, over.Agent}, {&want.Effort, over.Effort}, {&want.Cores, over.Cores}, {&want.Memory, over.Memory},
	} {
		if c.from != "" {
			*c.to = c.from
		}
	}
	return want
}

// planChildChoices resolves a child's choices at its plan's approval:
// the revision's, else the defaults of the parent's project
// (planDefaults; a child has no row yet).
func (r Router) planChildChoices(want PlanChoices, proj profile.Project, st State) (PlanChoices, refusal) {
	return r.planDefaults(want, proj, *st.Defaults, *st.TaskResources)
}

// planDefaults fills what want leaves empty with the inherited defaults
// and checks every choice against the trusted configuration: the agent
// with the project's default agent, else its auto_assign_variant, else
// default_variant (as a create-task's); the effort with the project's
// default effort for its default agent, else the agent's own; the cores
// and memory with the project's default, else the global one, else the
// dispatch configuration's, each skipped when no longer listed (as a run
// skips it), and "" when none is. An agent, effort, cores or memory want
// names that the configuration does not list is refused.
func (r Router) planDefaults(want PlanChoices, proj profile.Project, d ProjectDefaults, res Resources) (PlanChoices, refusal) {
	agent, effort := r.newTaskAgent(proj, d, event.CommandNewTask{Agent: want.Agent, Effort: want.Effort})
	variant, known := r.Config.Variants[agent]
	switch {
	case agent == "":
		return want, refusal{Reject, ReasonNoDefaultAgent}
	case !known:
		return want, refusal{Reject, ReasonUnknownAgent}
	case effort == "":
		effort = variant.Effort
	}
	switch {
	case !slices.Contains(r.Config.Runners[variant.Runner].Efforts, effort):
		return want, refusal{Reject, ReasonUnknownEffort}
	case want.Cores != "" && !slices.Contains(r.Choices.Cores, want.Cores):
		return want, refusal{Reject, ReasonUnknownCores}
	case want.Memory != "" && !slices.Contains(r.Choices.Memory, want.Memory):
		return want, refusal{Reject, ReasonUnknownMemory}
	}
	got := PlanChoices{Agent: agent, Effort: effort, Cores: want.Cores, Memory: want.Memory}
	if got.Cores == "" {
		got.Cores = firstChoice(r.Choices.Cores, res.DefaultCores, res.GlobalDefaultCores, r.Choices.DefaultCores)
	}
	if got.Memory == "" {
		got.Memory = firstChoice(r.Choices.Memory, res.DefaultMemory, res.GlobalDefaultMemory, r.Choices.DefaultMemory)
	}
	return got, refusal{}
}

// firstChoice is the first of names choices lists, "" when it lists
// none ("" is never a choice): the default a run of a task without a
// choice takes (dispatch's firstListed).
func firstChoice(choices []string, names ...string) string {
	for _, name := range names {
		if name != "" && slices.Contains(choices, name) {
			return name
		}
	}
	return ""
}

// mustJSON is v as JSON: a plain struct always marshals.
func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}
