package config

import (
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// triageWorker is a worker with the alert triage on and the given
// families' prompts.
func triageWorker(prompts map[run.Family]string) Worker {
	w := wakeWorker(prompts)
	w.Routing.AlertTriage = &profile.AlertTriage{Project: "hollingsworth"}
	return w
}

func TestCheckAlertTriage(t *testing.T) {
	missing := "GORDON_DISPATCH_CONFIG_FILE: the routing file's alert_triage needs an alert-triage template"
	unquoted := "GORDON_DISPATCH_CONFIG_FILE: the alert-triage template's prompt must quote {{.alerts}}"
	cases := map[string]struct {
		w    Worker
		want string
	}{
		"quoted":          {triageWorker(map[run.Family]string{run.AlertTriage: "Causes:\n{{.alerts}}"}), ""},
		"quoted, spaced":  {triageWorker(map[run.Family]string{run.AlertTriage: "{{ .alerts }}"}), ""},
		"no template":     {triageWorker(nil), missing},
		"only a prefix":   {triageWorker(map[run.Family]string{run.AlertTriage: "{{.alerts_count}}"}), unquoted},
		"a field path":    {triageWorker(map[run.Family]string{run.AlertTriage: "{{.alerts.count}}"}), unquoted},
		"dashed":          {triageWorker(map[run.Family]string{run.AlertTriage: "{{.alerts-x}}"}), unquoted},
		"piped":           {triageWorker(map[run.Family]string{run.AlertTriage: "{{.alerts | printf \"%s\"}}"}), ""},
		"not quoted":      {triageWorker(map[run.Family]string{run.AlertTriage: "{{.causes}}"}), unquoted},
		"triage off":      {wakeWorker(nil), ""},
		"no Kelos config": {Worker{Routing: profile.Config{AlertTriage: &profile.AlertTriage{}}}, ""},
	}
	for name, c := range cases {
		var r reader
		r.checkAlertTriage(c.w)
		err := r.err()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v, want accepted", name, err)
		case c.want != "" && (err == nil || err.Error() != c.want):
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}
