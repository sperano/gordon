package config

import (
	"regexp"

	"github.com/sperano/gordon/internal/run"
)

// AlertsDataKey is the template datum an alert-triage Task template must
// quote: the batch's cause keys.
const AlertsDataKey = ".alerts"

// alertsDatum matches the datum itself, not a longer one it prefixes
// (.alerts_count) nor a field path under it (.alerts.count).
var alertsDatum = regexp.MustCompile(regexp.QuoteMeta(AlertsDataKey) + `($|[^\pL\pN_.-])`)

// checkAlertTriage refuses a routing file with an alert_triage whose
// dispatch configuration has no alert-triage Task template, or one whose
// prompt does not quote {{.alerts}}: every batch's run would be refused,
// or would start without its causes.
func (r *reader) checkAlertTriage(c Worker) {
	if c.Routing.AlertTriage == nil || c.Kelos == nil {
		return
	}
	f, ok := c.Kelos.Dispatch.Families[run.AlertTriage]
	switch {
	case !ok:
		r.fail("GORDON_DISPATCH_CONFIG_FILE: the routing file's alert_triage needs an %s template", run.AlertTriage)
	case !alertsDatum.MatchString(f.Prompt):
		r.fail("GORDON_DISPATCH_CONFIG_FILE: the %s template's prompt must quote {{%s}}", run.AlertTriage, AlertsDataKey)
	}
}
