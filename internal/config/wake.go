package config

import (
	"regexp"

	"github.com/sperano/gordon/internal/run"
)

// WakeDataKey is the template datum a vikunja-wake Task template must
// quote: what happened to each subtask the agent waited for.
const WakeDataKey = ".wake"

// wakeDatum matches the datum itself, not a longer one it prefixes
// (.wake_id, .wakeup).
var wakeDatum = regexp.MustCompile(regexp.QuoteMeta(WakeDataKey) + `($|[^\pL\pN_])`)

// checkWake refuses a wake Task template (vikunja-wake,
// vikunja-wake-discuss) whose prompt does not quote the wake's results
// (.wake itself: .wake_id alone does not count): its run would wake the
// agent without telling it what happened. A dispatch configuration without the template is
// still accepted (an older one): each wake then posts its results and
// leaves the task waiting on the owner, its run refused for want of a
// template (dispatch.CodeNoTemplate), and the worker logs an error at
// start (MissingWakeTemplates).
func (r *reader) checkWake(c Worker) {
	if c.Kelos == nil {
		return
	}
	for _, fam := range run.WakeFamilies {
		f, ok := c.Kelos.Dispatch.Families[fam]
		if ok && !wakeDatum.MatchString(f.Prompt) {
			r.fail("GORDON_DISPATCH_CONFIG_FILE: the %s template's prompt must quote {{%s}}", fam, WakeDataKey)
		}
	}
}

// MissingWakeTemplates are the wake families the worker's dispatch
// configuration has no Task template for: their wakes start no run.
func (c Worker) MissingWakeTemplates() []run.Family {
	if c.Kelos == nil {
		return nil
	}
	var out []run.Family
	for _, fam := range run.WakeFamilies {
		if _, ok := c.Kelos.Dispatch.Families[fam]; !ok {
			out = append(out, fam)
		}
	}
	return out
}
