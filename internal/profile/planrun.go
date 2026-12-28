package profile

import "fmt"

// ModePlan is a plan run's mode (run.TaskPlan): the planning request of
// a task whose project Session was busy, run in its own Kelos Task. It
// is read-only, and its profile is its project's Profiles[ModePlan]
// alone: a project without one keeps every planning request on its
// Session.
const ModePlan Mode = "plan"

// PlanRuns reports whether the project named project runs a planning
// request in its own Kelos Task while its ask Session is busy: it has an
// ask Session and a plan profile.
func (c Config) PlanRuns(project string) bool {
	p, ok := c.projectByName(project)
	return ok && p.AskSession != nil && p.Profiles[ModePlan] != ""
}

// PlanRunProjects are the projects whose planning requests may run in
// their own Kelos Task (PlanRuns), in configuration order.
func (c Config) PlanRunProjects() []string {
	var out []string
	for _, p := range c.Projects {
		if c.PlanRuns(p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

// ValidatePlanRuns refuses a project's plan profile that is missing or
// writes, and one on a project without an ask Session, whose planning
// requests never reach a Session to be busy.
func (c Config) ValidatePlanRuns() error {
	for _, p := range c.Projects {
		name := p.Profiles[ModePlan]
		if name == "" {
			continue
		}
		if p.AskSession == nil {
			return fmt.Errorf("projects: %s: profiles %s needs an ask_session", p.Name, ModePlan)
		}
		prof, ok := c.Profiles[name]
		if !ok {
			return fmt.Errorf("projects: %s: %w", p.Name, refuse(CodeUnknownProfile, "profile %q", name))
		}
		if err := c.checkProfile(name, prof, ModePlan); err != nil {
			return fmt.Errorf("projects: %s: %w", p.Name, err)
		}
	}
	return nil
}
