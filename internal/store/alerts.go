package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/route"
)

// recordAlerts records a notification's alerts in its decision's
// transaction: each firing once (by fingerprint and start), counted on
// its cause as pending for the alert pass, and each firing's resolution
// once. A resolution of a firing never seen is recorded too (the firing
// row with its end): its cause's resolution is pending, its firings
// uncounted.
func recordAlerts(ctx context.Context, tx pgx.Tx, in *route.AlertIntake) error {
	if in == nil {
		return nil
	}
	// Each alert's statement locks its firing, then its cause: in cause
	// key order, the order the alert pass locks causes in, and within a
	// cause by firing, so two intakes never lock one cause's firings in
	// opposite orders.
	alerts := slices.Clone(in.Alerts)
	slices.SortFunc(alerts, compareIntakeAlerts)
	for _, a := range alerts {
		var err error
		if a.Status == alert.Resolved {
			_, err = tx.Exec(ctx, `WITH f AS (
					INSERT INTO alert_firings (fingerprint, starts_at, cause_key, resolved_at) VALUES ($1, $2, $3, $4)
					ON CONFLICT (fingerprint, starts_at) DO UPDATE SET resolved_at = EXCLUDED.resolved_at
						WHERE alert_firings.resolved_at IS NULL
					RETURNING cause_key)
				INSERT INTO alert_causes (key, alertname, severity, resolved_pending, last_resolved_at)
				SELECT f.cause_key, $5, $6, true, $4 FROM f
				ON CONFLICT (key) DO UPDATE SET resolved_pending = true,
					last_resolved_at = greatest(alert_causes.last_resolved_at, EXCLUDED.last_resolved_at),
					updated_at = now()`,
				a.Fingerprint, a.StartsAt, a.Cause, a.EndsAt, a.Name, a.Severity)
		} else {
			_, err = tx.Exec(ctx, `WITH f AS (
					INSERT INTO alert_firings (fingerprint, starts_at, cause_key) VALUES ($1, $2, $3)
					ON CONFLICT DO NOTHING RETURNING cause_key)
				INSERT INTO alert_causes (key, alertname, severity, fire_count, fired_pending, last_fired_at)
				SELECT f.cause_key, $4, $5, 1, 1, $2 FROM f
				ON CONFLICT (key) DO UPDATE SET fire_count = alert_causes.fire_count + 1,
					fired_pending = alert_causes.fired_pending + 1,
					last_fired_at = greatest(alert_causes.last_fired_at, EXCLUDED.last_fired_at),
					severity = EXCLUDED.severity, updated_at = now()`,
				a.Fingerprint, a.StartsAt, a.Cause, a.Name, a.Severity)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// compareIntakeAlerts orders alerts by cause, fingerprint and start: the
// order recordAlerts locks their rows in.
func compareIntakeAlerts(a, b route.IntakeAlert) int {
	if c := strings.Compare(a.Cause, b.Cause); c != 0 {
		return c
	}
	if c := strings.Compare(a.Fingerprint, b.Fingerprint); c != 0 {
		return c
	}
	return a.StartsAt.Compare(b.StartsAt)
}

// AlertCause is a cause as the alert pass reads it; a zero time is one
// not set.
type AlertCause struct {
	Key             string
	AlertName       string
	Severity        string
	FireCount       int
	FiredPending    int
	LastFiredAt     time.Time
	ResolvedPending bool
	LastResolvedAt  time.Time
	QueuedAt        time.Time
	DispatchedAt    time.Time
}

// Queued reports a cause waiting for a batch.
func (c AlertCause) Queued() bool { return !c.QueuedAt.IsZero() }

// AlertSnapshot is what one alert pass decides from, read under the
// alert lock.
type AlertSnapshot struct {
	Now time.Time
	// Pending are the causes with events the pass has not handled, by
	// key; Queued the causes waiting for a batch, oldest first.
	Pending []AlertCause
	Queued  []AlertCause
	// Open is each pending cause's open triage task (its task key), the
	// newest; Closed the pending causes with a done or won't-do one.
	Open   map[string]int64
	Closed map[string]bool
	// RunsToday counts the batches of the rolling day before Now.
	RunsToday int
	// LastBatch and LastBatchTask are the newest batch and its task, 0
	// for none.
	LastBatch, LastBatchTask int64
}

// AlertNotice is a model-free comment the pass records on a task's
// thread, once per key.
type AlertNotice struct {
	Task int64
	Key  string
	Kind string
	Body string
}

// AlertBatchPlan is a batch to make: its causes, and its task's fields.
type AlertBatchPlan struct {
	Causes []string
	Task   TaskRow
}

// AlertPlan is what an alert pass writes.
type AlertPlan struct {
	// Handled are the causes whose pending events the pass handled.
	Handled []string
	// Queue are the causes that wait for a batch from Now; Unqueue the
	// queued ones dropped.
	Queue   []string
	Unqueue []string
	Notices []AlertNotice
	Batch   *AlertBatchPlan
}

// AlertPassed is what an alert pass wrote: its batch (0: none) with the
// batch's task, the notices recorded (not recorded before), and the
// causes left waiting.
type AlertPassed struct {
	Batch, Task int64
	Notices     []AlertNotice
	Waiting     int
	// Pruned counts the resolved firings dropped past their retention.
	Pruned int64
}

// AlertFiringRetention is how long a resolved firing is kept: long past
// any resend of it by Alertmanager, which would count it again once
// dropped. A firing never resolved is kept, so its resends never count
// twice.
const AlertFiringRetention = 30 * 24 * time.Hour

// alertLock serializes the alert passes of every worker.
const alertLock = `SELECT pg_advisory_xact_lock(hashtext('gordon/alert-pass'))`

// AlertCreateKind is the create key kind of an alert batch's task.
const AlertCreateKind = "alert-batch"

// alertDay is the window of the daily run limit.
const alertDay = 24 * time.Hour

// AlertPass runs one alert pass in one transaction under the alert lock:
// it reads the snapshot (the triage tasks found by label, their
// descriptions holding a cause key), asks plan for the writes and makes
// them. author signs the notices.
func (s *Store) AlertPass(ctx context.Context, now time.Time, label, author string,
	plan func(AlertSnapshot) AlertPlan) (AlertPassed, error) {
	var out AlertPassed
	// On its own, outside the pass's transaction: it locks firings, which
	// an intake locks before their causes.
	tag, err := s.pool.Exec(ctx, `DELETE FROM alert_firings WHERE resolved_at < $1`,
		now.Add(-AlertFiringRetention))
	if err != nil {
		return out, err
	}
	pruned := tag.RowsAffected()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, alertLock); err != nil {
			return err
		}
		snap, err := readAlertSnapshot(ctx, tx, now, label)
		if err != nil {
			return err
		}
		out, err = applyAlertPlan(ctx, tx, now, author, plan(snap))
		return err
	})
	out.Pruned = pruned
	return out, err
}
