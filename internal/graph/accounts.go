package graph

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/profile"
)

// accountChoices are runner r's accounts, by name, its default marked,
// but those off (offAccounts); never nil. Its default stays even when
// the settings name it off (a routing change made it the default after
// the edit), since its runs take it all the same (dispatch's
// offeredChoice).
func accountChoices(r profile.Runner, off []string) []AccountChoice {
	out := make([]AccountChoice, 0, len(r.Accounts))
	for _, name := range r.AccountNames() {
		if name == r.DefaultAccount || !slices.Contains(off, name) {
			out = append(out, AccountChoice{Name: name, Default: name == r.DefaultAccount})
		}
	}
	return out
}

// variantAccounts are the accounts a task of agent variant may choose:
// its runner's but those off; none for a variant or runner the
// configuration does not know.
func (r *Resolver) variantAccounts(variant string, off []string) []AccountChoice {
	runner, _ := r.Routing.RunnerOf(variant)
	return accountChoices(runner, off)
}

// offAccounts are the accounts the global settings do not offer at r's
// clock (route.AccountSettings.OffAt), as the worker reads them.
func (r *Resolver) offAccounts(ctx context.Context) ([]string, error) {
	g, err := r.Store.GlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	return g.Accounts.OffAt(r.now()), nil
}

// taskAccounts are the accounts a set-account of a task of project
// assigned agent may name: the runner's of its agent, else of the
// project's default agent, else of the configuration's default_variant,
// as the router checks a set-account (route.Router.taskAgent), but those
// the global settings do not offer; none in a project the configuration
// does not name (the worker decides no command on its tasks).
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
	off, err := r.offAccounts(ctx)
	if err != nil {
		return nil, err
	}
	return r.variantAccounts(agent, off), nil
}
