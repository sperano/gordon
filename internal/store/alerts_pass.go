package store

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

const alertCauseColumns = `key, alertname, severity, fire_count, fired_pending, last_fired_at, resolved_pending,
	last_resolved_at, queued_at, dispatched_at`

func scanAlertCause(r pgx.CollectableRow) (AlertCause, error) {
	var c AlertCause
	var fired, resolved, queued, dispatched *time.Time
	err := r.Scan(&c.Key, &c.AlertName, &c.Severity, &c.FireCount, &c.FiredPending, &fired, &c.ResolvedPending,
		&resolved, &queued, &dispatched)
	for _, t := range []struct {
		from *time.Time
		to   *time.Time
	}{{fired, &c.LastFiredAt}, {resolved, &c.LastResolvedAt}, {queued, &c.QueuedAt}, {dispatched, &c.DispatchedAt}} {
		if t.from != nil {
			*t.to = t.from.UTC()
		}
	}
	return c, err
}

// readAlertSnapshot reads the pass's causes, each locked, their triage
// tasks, and the open alert batches with their runs, links and found
// triage tasks.
func readAlertSnapshot(ctx context.Context, tx pgx.Tx, now time.Time, labels AlertLabels) (AlertSnapshot, error) {
	snap := AlertSnapshot{Now: now, Open: map[string]int64{}, Closed: map[string]bool{}}
	var err error
	if err = lockAlertCauses(ctx, tx, &snap); err != nil {
		return snap, err
	}
	if err = triageTasks(ctx, tx, labels.Triage, &snap); err != nil {
		return snap, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM alert_batches WHERE created_at > $1`,
		now.Add(-alertDay)).Scan(&snap.RunsToday); err != nil {
		return snap, err
	}
	err = tx.QueryRow(ctx, `SELECT id, coalesce(task_id, 0) FROM alert_batches ORDER BY id DESC LIMIT 1`).
		Scan(&snap.LastBatch, &snap.LastBatchTask)
	if err != nil && err != pgx.ErrNoRows {
		return snap, err
	}
	snap.Batches, err = readOpenBatches(ctx, tx, labels)
	return snap, err
}

// lockAlertCauses reads and locks the pending and the queued causes in
// one statement, in key order, the order recordAlerts locks a
// notification's causes in, so the pass and an intake never wait on
// each other's locks in a cycle.
func lockAlertCauses(ctx context.Context, tx pgx.Tx, snap *AlertSnapshot) error {
	rows, err := tx.Query(ctx, `SELECT `+alertCauseColumns+` FROM alert_causes
		WHERE fired_pending > 0 OR resolved_pending OR queued_at IS NOT NULL ORDER BY key FOR UPDATE`)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, scanAlertCause)
	if err != nil {
		return err
	}
	for _, c := range all {
		if c.FiredPending > 0 || c.ResolvedPending {
			snap.Pending = append(snap.Pending, c)
		}
		if c.Queued() {
			snap.Queued = append(snap.Queued, c)
		}
	}
	slices.SortStableFunc(snap.Queued, func(a, b AlertCause) int { return a.QueuedAt.Compare(b.QueuedAt) })
	return nil
}

// keyChars are the characters a cause key is made of: a description
// holds a key only where neither neighbour is one, so one key is never
// found inside a longer one (alert/A/ns/web in alert/A/ns/web-api).
const keyChars = `A-Za-z0-9._:/-`

// withLabel is the FROM list of the labelled tasks' reads, which keep
// the labels l titled $1 (task_labels_title) and read each one's task t
// by its key.
// OFFSET 0 keeps the planner from flattening the lateral subquery, so a
// condition on t's description is tested on those rows alone, never
// pushed down into a scan of every task's description.
const withLabel = `task_labels l
	CROSS JOIN LATERAL (SELECT * FROM tasks t WHERE t.id = l.task_id OFFSET 0) t`

// triageTasksQuery is triageTasks' read: for each key of $2, the tasks
// not deleted carrying label $1 whose description contains it, the
// highest id first.
const triageTasksQuery = `SELECT k.key, t.id, t.status IN ('done', 'wont_do'), coalesce(t.description, '')
	FROM ` + withLabel + `
	CROSS JOIN unnest($2::text[]) AS k(key)
	WHERE l.title = $1 AND t.deleted_at IS NULL AND position(k.key in coalesce(t.description, '')) > 0
	ORDER BY k.key, t.id DESC`

// triageTasks records, for each pending cause, its newest open triage
// task, and whether a closed one exists: the tasks carrying label whose
// description holds the key on its own. One statement reads them for
// every pending key.
func triageTasks(ctx context.Context, tx pgx.Tx, label string, snap *AlertSnapshot) error {
	if len(snap.Pending) == 0 {
		return nil
	}
	keys := make([]string, len(snap.Pending))
	for i, c := range snap.Pending {
		keys[i] = c.Key
	}
	rows, err := tx.Query(ctx, triageTasksQuery, label, keys)
	if err != nil {
		return err
	}
	type found struct {
		key         string
		task        int64
		closed      bool
		description string
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (found, error) {
		var f found
		err := r.Scan(&f.key, &f.task, &f.closed, &f.description)
		return f, err
	})
	if err != nil {
		return err
	}
	holds := map[string]*regexp.Regexp{}
	for _, f := range all {
		h := holds[f.key]
		if h == nil {
			h = keyPattern(f.key)
			holds[f.key] = h
		}
		switch {
		case !h.MatchString(f.description):
		case f.closed:
			snap.Closed[f.key] = true
		case snap.Open[f.key] == 0:
			snap.Open[f.key] = f.task
		}
	}
	return nil
}

func applyAlertPlan(ctx context.Context, tx pgx.Tx, now time.Time, author string, p AlertPlan) (AlertPassed, error) {
	var out AlertPassed
	for _, q := range []struct {
		sql  string
		keys []string
	}{
		{`UPDATE alert_causes SET fired_pending = 0, resolved_pending = false, updated_at = $2 WHERE key = ANY($1)`, p.Handled},
		{`UPDATE alert_causes SET queued_at = $2, updated_at = $2 WHERE key = ANY($1) AND queued_at IS NULL`, p.Queue},
		{`UPDATE alert_causes SET queued_at = NULL, updated_at = $2 WHERE key = ANY($1)`, p.Unqueue},
	} {
		if len(q.keys) == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, q.sql, q.keys, now); err != nil {
			return out, err
		}
	}
	for _, n := range p.Notices {
		added, err := recordAlertNotice(ctx, tx, author, n)
		if err != nil {
			return out, err
		}
		if added {
			out.Notices = append(out.Notices, n)
		}
	}
	if p.Batch != nil {
		var err error
		if out.Batch, out.Task, err = createAlertBatch(ctx, tx, now, *p.Batch); err != nil {
			return out, err
		}
	}
	if err := applyBatchPlan(ctx, tx, now, p); err != nil {
		return out, err
	}
	out.Links, out.Closed = p.Links, p.Close
	err := tx.QueryRow(ctx, `SELECT count(*) FROM alert_causes WHERE queued_at IS NOT NULL`).Scan(&out.Waiting)
	return out, err
}

// recordAlertNotice records n on its task's thread unless its key was
// recorded before.
func recordAlertNotice(ctx context.Context, tx pgx.Tx, author string, n AlertNotice) (bool, error) {
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, n.Task); err != nil {
		return false, err
	}
	e := withoutNUL(TranscriptEntry{TaskID: n.Task, Key: n.Key, Source: SourceGordon, Kind: KindNotice,
		Author: author, Detail: n.Kind, Body: n.Body})
	tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, body, key)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (key) DO NOTHING`,
		e.TaskID, string(e.Source), string(e.Kind), e.Author, e.Detail, e.Body, e.Key)
	return err == nil && tag.RowsAffected() == 1, err
}

// createAlertBatch inserts the batch, its task (in the backlog, its
// Markdown description the batch's, created under the batch's create
// key) and the synthetic delivery whose decision dispatches its run, and
// takes its causes off the queue, their cooldown starting now.
func createAlertBatch(ctx context.Context, tx pgx.Tx, now time.Time, b AlertBatchPlan) (batch, task int64, err error) {
	if err = tx.QueryRow(ctx, `INSERT INTO alert_batches (created_at, causes) VALUES ($1, $2) RETURNING id`,
		now, b.Causes).Scan(&batch); err != nil {
		return 0, 0, err
	}
	t := b.Task
	description := ""
	if t.Description != nil {
		description = *t.Description
	}
	createKey := CreateKey(AlertCreateKind, strconv.FormatInt(batch, 10))
	if err = tx.QueryRow(ctx, `INSERT INTO tasks (project, title, status, mode, agent, effort, description,
			description_format, create_key)
		VALUES ($1, $2, 'backlog', $3, nullif($4, ''), nullif($5, ''), $6, $7, $8) RETURNING id`,
		t.Project, t.Title, string(t.Mode), t.Agent, t.Effort, description, string(FormatMarkdown), createKey).
		Scan(&task); err != nil {
		return 0, 0, fmt.Errorf("alert batch %d's task: %w", batch, err)
	}
	if _, err = tx.Exec(ctx, `UPDATE alert_batches SET task_id = $2 WHERE id = $1`, batch, task); err != nil {
		return 0, 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE alert_causes SET queued_at = NULL, dispatched_at = $2, batch_id = $3,
		updated_at = $2 WHERE key = ANY($1)`, b.Causes, now, batch); err != nil {
		return 0, 0, err
	}
	d, err := AlertBatchDelivery(event.AlertBatch{ID: batch, Task: task, Project: t.Project, Causes: b.Causes})
	if err != nil {
		return 0, 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body)
	return batch, task, err
}

// AlertBatchDelivery is the synthetic delivery of batch b, which the
// worker routes into its triage run; it fails on a batch Validate
// refuses.
func AlertBatchDelivery(b event.AlertBatch) (Delivery, error) {
	if err := b.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return Delivery{}, err
	}
	key := event.AlertBatchDeliveryKey(b.ID)
	return Delivery{Source: event.SourceAlertmanager, DeliveryKey: key, RequestKey: key, Kind: event.AlertBatchKind,
		Headers: map[string]string{SyntheticHeader: event.SyntheticAlertBatch}, Body: raw}, nil
}
