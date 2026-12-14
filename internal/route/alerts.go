package route

import (
	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Alert reasons.
const (
	// ReasonAlertTriageOff ignores an Alertmanager delivery while the
	// routing file has no alert_triage.
	ReasonAlertTriageOff = "alert-triage-off"
	// ReasonAlertsRecorded is a notification whose alerts the decision
	// records (Decision.Alerts) for the alert pass.
	ReasonAlertsRecorded = "alerts-recorded"
)

// AlertIntake is what a notification's decision records: its sanitized
// alerts, each under its cause key. The store writes it in the
// decision's transaction (alert_firings, alert_causes).
type AlertIntake struct {
	Alerts []IntakeAlert `json:"alerts"`
}

// IntakeAlert is one alert and its cause.
type IntakeAlert struct {
	alert.Alert
	Cause string `json:"cause"`
}

// alertNotification records a notification's alerts; the alert pass
// decides what they start.
func (r Router) alertNotification(ev event.Event) Decision {
	fd := r.family(run.AlertIntake, "")
	if r.Config.AlertTriage == nil {
		fd.Outcome, fd.Reason = Ignore, ReasonAlertTriageOff
		return Decision{Families: []FamilyDecision{fd}}
	}
	intake := &AlertIntake{Alerts: []IntakeAlert{}}
	for _, a := range ev.Alerts.Notification.Alerts {
		intake.Alerts = append(intake.Alerts, IntakeAlert{Alert: a, Cause: alert.CauseKey(a)})
	}
	fd.Outcome, fd.Reason = Act, ReasonAlertsRecorded
	return Decision{Families: []FamilyDecision{fd}, Alerts: intake}
}

// alertBatch dispatches a batch's triage run: the run of the batch's
// Gordon task, in the triage mode, with the alert triage's variant and
// effort. The task, created in the backlog with its batch, becomes
// running with the run.
func (r Router) alertBatch(ev event.Event, led Ledger) Decision {
	b := ev.Alerts.Batch
	cfg := r.Config.AlertTriage
	fd := r.family(run.AlertTriage, b.Project)
	if cfg == nil {
		fd.Outcome, fd.Reason = Ignore, ReasonAlertTriageOff
		return Decision{Families: []FamilyDecision{fd}}
	}
	id := run.Identity{Family: run.AlertTriage, Project: b.Project, Variant: cfg.Variant, TaskID: b.Task,
		Batch: b.ID}.Keyed(run.TaskKey{GordonID: b.Task})
	_, _, ok := r.submit(&fd, led, id, profile.Request{Project: b.Project, Variant: cfg.Variant,
		Mode: profile.ModeTriage, Effort: cfg.Effort})
	dec := Decision{Families: []FamilyDecision{fd}}
	if ok {
		dec.StatusChange = &StatusChange{TaskID: b.Task, Status: StatusRunning, From: []string{StatusBacklog}}
	}
	return dec
}
