package config

import (
	"regexp"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// planDatum matches the plan datum itself, not a longer one it prefixes
// (.plan_id) nor a field path under it (.plan.text).
var planDatum = regexp.MustCompile(regexp.QuoteMeta(dispatch.PlanDataKey) + `($|[^\pL\pN_.-])`)

// checkPlanRuns refuses a routing file with a project that runs its
// plans in their own Kelos Task (a plan profile) whose dispatch
// configuration has no task-plan Task template, or one whose prompt does
// not quote {{.plan}}: every plan run would be refused, or would start
// without its planning instructions.
func (r *reader) checkPlanRuns(c Worker) {
	if len(c.Routing.PlanRunProjects()) == 0 || c.Kelos == nil {
		return
	}
	f, ok := c.Kelos.Dispatch.Families[run.TaskPlan]
	switch {
	case !ok:
		r.fail("GORDON_DISPATCH_CONFIG_FILE: the routing file's plan profiles need a %s template", run.TaskPlan)
	case !planDatum.MatchString(f.Prompt):
		r.fail("GORDON_DISPATCH_CONFIG_FILE: the %s template's prompt must quote {{%s}}", run.TaskPlan,
			dispatch.PlanDataKey)
	}
}
