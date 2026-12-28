package config

import "github.com/sperano/gordon/internal/profile"

// routingFileVar names the routing file every mode reads.
const routingFileVar = "GORDON_ROUTING_CONFIG_FILE"

// routingFile decodes the routing file onto an empty configuration and
// refuses one that lacks a key Gordon needs (profile.ValidateRequired):
// nothing it omits is taken from built-in values. ok is false when the
// variable is unset or the file was refused.
func (r *reader) routingFile() (routing profile.Config, ok bool) {
	if !r.jsonFile(routingFileVar, &routing) {
		return profile.Config{}, false
	}
	if err := routing.ValidateRequired(); err != nil {
		r.fail("%s: %v", routingFileVar, err)
		return profile.Config{}, false
	}
	return routing, true
}

// workerRouting reads the worker's routing file, which it requires, and
// the removed keys it still sets; it refuses a configuration any of the
// routing validators refuses.
func (r *reader) workerRouting() (profile.Config, []string) {
	if r.str(routingFileVar, "") == "" {
		r.fail("%s is required: the worker routes from it alone", routingFileVar)
		return profile.Config{}, nil
	}
	routing, ok := r.routingFile()
	if !ok {
		return profile.Config{}, nil
	}
	removed := removedRouting(&routing)
	for _, project := range routing.Projects {
		if project.AutoAssignVariant != "" && !routing.IsAgent(project.AutoAssignVariant) {
			r.fail("%s project %s: auto_assign_variant %q is not in variants",
				routingFileVar, project.Name, project.AutoAssignVariant)
		}
	}
	for _, validate := range []func() error{routing.ValidateRunners, routing.ValidateCapabilities,
		routing.ValidateOpsModes, routing.ValidatePushTasks, routing.ValidateMajorTasks, routing.ValidatePostMergeSteps,
		routing.ValidateAskSessions, routing.ValidateAlertTriage, routing.ValidatePlanRuns,
		routing.ValidateProjectNames} {
		if err := validate(); err != nil {
			r.fail("%s: %v", routingFileVar, err)
		}
	}
	if p := routing.Policy; p.MaxRoundsPerPR < 0 || p.SuggestionsMaxRounds < 0 {
		r.fail("%s policy max_rounds_per_pr and suggestions_max_rounds must not be negative", routingFileVar)
	}
	return routing, removed
}
