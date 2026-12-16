package config

import (
	"regexp"

	"github.com/sperano/gordon/internal/dispatch"
)

// SideBranchDataKey is the template datum a speculative resolution's Task
// template must quote: the side branch its run pushes to, never the pull
// request's own branch.
const SideBranchDataKey = ".side_branch"

// sideBranchDatum matches the datum itself, not a longer one it prefixes.
var sideBranchDatum = regexp.MustCompile(regexp.QuoteMeta(SideBranchDataKey) + `($|[^\pL\pN_])`)

// checkSiblingResolve refuses a speculative resolution's Task template
// (dispatch.SiblingConflictFamily) whose prompt does not quote
// {{.side_branch}}: its run would not be told where its resolution goes.
// A dispatch configuration without the template is accepted: Gordon then
// starts no speculative resolution (SiblingResolveOn).
func (r *reader) checkSiblingResolve(c Worker) {
	if c.Kelos == nil {
		return
	}
	f, ok := c.Kelos.Dispatch.Families[dispatch.SiblingConflictFamily]
	if ok && !sideBranchDatum.MatchString(f.Prompt) {
		r.fail("GORDON_DISPATCH_CONFIG_FILE: the %s template's prompt must quote {{%s}}",
			dispatch.SiblingConflictFamily, SideBranchDataKey)
	}
}

// SiblingResolveOn reports the worker's dispatch configuration has a
// speculative resolution's Task template: the router starts them only
// then (route.Router.SiblingResolve).
func (c Worker) SiblingResolveOn() bool {
	if c.Kelos == nil {
		return false
	}
	_, ok := c.Kelos.Dispatch.Families[dispatch.SiblingConflictFamily]
	return ok
}
