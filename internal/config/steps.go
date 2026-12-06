package config

import (
	"github.com/sperano/gordon/internal/run"
)

// checkSteps refuses allowlisted post-merge steps the dispatch
// configuration could not build: no post-merge-steps Task template, or a
// recipe profile it has no entry for. No recipe checks nothing.
func (r *reader) checkSteps(c Worker) {
	s := c.Routing.PostMergeSteps
	if !s.Enabled() || c.Kelos == nil {
		return
	}
	d := c.Kelos.Dispatch
	if _, ok := d.Families[run.PostMergeSteps]; !ok {
		r.fail("GORDON_DISPATCH_CONFIG_FILE: families has no %s template, which post_merge_steps needs",
			run.PostMergeSteps)
	}
	for _, rec := range s.Recipes {
		if _, ok := d.Profiles[rec.Profile]; !ok {
			r.fail("GORDON_DISPATCH_CONFIG_FILE: profiles has no %q, post_merge_steps recipe %q's profile",
				rec.Profile, rec.Name)
		}
	}
}
