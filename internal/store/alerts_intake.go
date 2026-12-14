package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/route"
)

// recordAlerts records a notification's alerts in its decision's
// transaction: each firing once (by fingerprint and start), counted on
// its cause as pending for the alert pass, and each firing's resolution
// once. A resolution of a firing never seen is recorded too (the firing
// row with its end): its cause's resolution is pending, its firings
// uncounted.
//
// It locks every firing before any cause, each in one order (firings by
// cause, fingerprint and start; causes by key, the order the alert pass
// locks causes in), so two intakes sharing firings or causes never wait
// on each other in a cycle.
func recordAlerts(ctx context.Context, tx pgx.Tx, in *route.AlertIntake) error {
	if in == nil {
		return nil
	}
	var changed []route.IntakeAlert
	for _, a := range firingOrder(in.Alerts) {
		ok, err := recordFiring(ctx, tx, a)
		if err != nil {
			return err
		}
		if ok {
			changed = append(changed, a)
		}
	}
	for _, u := range causeUpdates(changed) {
		if err := recordCause(ctx, tx, u); err != nil {
			return err
		}
	}
	return nil
}

// recordFiring inserts a firing, or its resolution, and reports whether
// it is new: a firing not seen before, or the first resolution of one.
func recordFiring(ctx context.Context, tx pgx.Tx, a route.IntakeAlert) (bool, error) {
	var tag pgconn.CommandTag
	var err error
	if a.Status == alert.Resolved {
		tag, err = tx.Exec(ctx, `INSERT INTO alert_firings (fingerprint, starts_at, cause_key, resolved_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (fingerprint, starts_at) DO UPDATE SET resolved_at = EXCLUDED.resolved_at
				WHERE alert_firings.resolved_at IS NULL`,
			a.Fingerprint, a.StartsAt, a.Cause, a.EndsAt)
	} else {
		tag, err = tx.Exec(ctx, `INSERT INTO alert_firings (fingerprint, starts_at, cause_key)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			a.Fingerprint, a.StartsAt, a.Cause)
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// recordCause adds one cause's new firings and resolutions to it. A
// cause with no new firing keeps its severity.
func recordCause(ctx context.Context, tx pgx.Tx, u causeUpdate) error {
	_, err := tx.Exec(ctx, `INSERT INTO alert_causes (key, alertname, severity, fire_count, fired_pending,
			last_fired_at, resolved_pending, last_resolved_at)
		VALUES ($1, $2, $3, $4, $4, $5, $6, $7)
		ON CONFLICT (key) DO UPDATE SET fire_count = alert_causes.fire_count + EXCLUDED.fire_count,
			fired_pending = alert_causes.fired_pending + EXCLUDED.fired_pending,
			last_fired_at = greatest(alert_causes.last_fired_at, EXCLUDED.last_fired_at),
			severity = CASE WHEN EXCLUDED.fire_count > 0 THEN EXCLUDED.severity ELSE alert_causes.severity END,
			resolved_pending = alert_causes.resolved_pending OR EXCLUDED.resolved_pending,
			last_resolved_at = greatest(alert_causes.last_resolved_at, EXCLUDED.last_resolved_at),
			updated_at = now()`,
		u.Key, u.Name, u.Severity, u.Fired, nullTime(u.LastFired), u.Resolved, nullTime(u.LastResolved))
	return err
}

// nullTime is t, or NULL for a zero time.
func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// causeUpdate is what one notification adds to a cause: its new
// firings (counted, the newest start, the severity of the last one in
// firing order) and whether a firing of it resolved (the latest end).
type causeUpdate struct {
	Key, Name, Severity string
	Fired               int
	LastFired           time.Time
	Resolved            bool
	LastResolved        time.Time
}

// causeUpdates folds the new firings and resolutions, in firing order,
// into one update per cause, by cause key.
func causeUpdates(changed []route.IntakeAlert) []causeUpdate {
	var out []causeUpdate
	for _, a := range changed {
		if len(out) == 0 || out[len(out)-1].Key != a.Cause {
			out = append(out, causeUpdate{Key: a.Cause, Name: a.Name, Severity: a.Severity})
		}
		u := &out[len(out)-1]
		if a.Status == alert.Resolved {
			u.Resolved = true
			u.LastResolved = latest(u.LastResolved, a.EndsAt)
			continue
		}
		u.Fired++
		u.LastFired = latest(u.LastFired, a.StartsAt)
		u.Severity = a.Severity
	}
	return out
}

// latest is the later of a and b.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// firingOrder is alerts by cause, fingerprint and start: the order
// recordAlerts locks firings in, which also groups each cause's alerts.
func firingOrder(alerts []route.IntakeAlert) []route.IntakeAlert {
	out := slices.Clone(alerts)
	slices.SortStableFunc(out, compareIntakeAlerts)
	return out
}

// compareIntakeAlerts orders alerts by cause, fingerprint and start.
func compareIntakeAlerts(a, b route.IntakeAlert) int {
	if c := strings.Compare(a.Cause, b.Cause); c != 0 {
		return c
	}
	if c := strings.Compare(a.Fingerprint, b.Fingerprint); c != 0 {
		return c
	}
	return a.StartsAt.Compare(b.StartsAt)
}
