package metrics

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/sperano/gordon/internal/alert"
)

// AlertStatuses are the status label values of AlertsReceived, and
// AlertDropped the one of the alerts dropped by the sanitizing.
var AlertStatuses = []string{string(alert.Firing), string(alert.Resolved), AlertDropped}

// AlertDropped is the AlertsReceived status of an alert that failed its
// checks.
const AlertDropped = "dropped"

// Alert pass results, the AlertTriagePasses result label.
const (
	AlertPassOK    = "ok"
	AlertPassError = "error"
)

// alerts creates the Alertmanager intake's and the alert pass's metrics.
func (m *Metrics) alerts() {
	m.AlertsReceived = counter("alerts_received_total",
		"Alerts in the Alertmanager notifications the receiver stored, by status (dropped: failed the sanitizing).",
		"status")
	m.AlertCausesQueued = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: namespace,
		Name: "alert_causes_queued", Help: "Alert causes waiting for a triage batch at the last alert pass."})
	m.AlertTriageRuns = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "alert_triage_runs_dispatched_total", Help: "Triage batches the alert pass queued, one run each."})
	m.AlertTriageDeferrals = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace,
		Name: "alert_triage_deferrals_total", Help: "Alert passes that held due causes back at the daily run limit."})
	m.AlertTriagePasses = counter("alert_triage_passes_total", "Alert passes by result.", "result")
	m.AlertComments = counter("alert_comments_total",
		"Model-free comments the alert pass recorded on triage and batch tasks, by kind (alert-fired, alert-resolved, alert-limit, "+
			"alert-summary, alert-batch-done).", "kind")
	m.Registry.MustRegister(m.AlertsReceived, m.AlertCausesQueued, m.AlertTriageRuns, m.AlertTriageDeferrals,
		m.AlertTriagePasses, m.AlertComments)
}
