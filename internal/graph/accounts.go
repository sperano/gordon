package graph

import (
	"context"

	"github.com/sperano/gordon/internal/profile"
)

// accountChoices are runner r's accounts, by name, its default marked;
// never nil.
func accountChoices(r profile.Runner) []AccountChoice {
	out := make([]AccountChoice, 0, len(r.Accounts))
	for _, name := range r.AccountNames() {
		out = append(out, AccountChoice{Name: name, Default: name == r.DefaultAccount})
	}
	return out
}

// variantAccounts are the accounts a task of agent variant may choose:
// its runner's; none for a variant or runner the configuration does not
// know.
func (r *Resolver) variantAccounts(variant string) []AccountChoice {
	runner, _ := r.Routing.RunnerOf(variant)
	return accountChoices(runner)
}

// taskAccounts are the accounts a set-account of a task of project
// assigned agent may name: the runner's of its agent, else of the
// project's default agent, else of the configuration's default_variant,
// as the router checks a set-account (route.Router.taskAgents); none in
// a project the configuration does not name (the worker decides no
// command on its tasks).
func (r *Resolver) taskAccounts(ctx context.Context, project, agent string) ([]AccountChoice, error) {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return []AccountChoice{}, nil
	}
	if agent == "" {
		d, err := r.defaults(ctx, project)
		if err != nil {
			return nil, err
		}
		agent = d.Agent
	}
	if agent == "" {
		agent = r.Routing.DefaultVariant
	}
	return r.variantAccounts(agent), nil
}
