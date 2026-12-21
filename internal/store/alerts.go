package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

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
	// Open is each pending cause's open triage task (its Gordon id), the
	// newest; Closed the pending causes with a done or won't-do one.
	Open   map[string]int64
	Closed map[string]bool
	// RunsToday counts the batches of the rolling day before Now.
	RunsToday int
	// LastBatch and LastBatchTask are the newest batch and its task, 0
	// for none.
	LastBatch, LastBatchTask int64
	// Batches are the open batches but the settled ones the owner holds
	// (the no-agent label), the unsettled first, each oldest first (at
	// most MaxOpenAlertBatches).
	Batches []AlertBatchState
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
	// Links relate open batches' tasks to the triage tasks their runs
	// filed or found open; Settle are the batches whose summary is final;
	// Close the batch tasks (Gordon ids) to close as done.
	Links  []AlertLink
	Settle []int64
	Close  []int64
}

// AlertPassed is what an alert pass wrote: its batch (0: none) with the
// batch's task, the notices recorded (not recorded before), the causes
// left waiting, and the batch tasks it linked and closed.
type AlertPassed struct {
	Batch, Task int64
	Links       []AlertLink
	Closed      []int64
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

// AlertLabels are the labels the alert pass reads tasks by: Triage
// finds the triage tasks, NoAgent (empty for none) marks a batch task
// the owner holds.
type AlertLabels struct {
	Triage, NoAgent string
}

// AlertPass runs one alert pass in one transaction under the alert lock:
// it reads the snapshot (the triage tasks found by labels.Triage, their
// descriptions holding a cause key), asks plan for the writes and makes
// them. author signs the notices.
func (s *Store) AlertPass(ctx context.Context, now time.Time, labels AlertLabels, author string,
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
		snap, err := readAlertSnapshot(ctx, tx, now, labels)
		if err != nil {
			return err
		}
		out, err = applyAlertPlan(ctx, tx, now, author, plan(snap))
		return err
	})
	out.Pruned = pruned
	return out, err
}
