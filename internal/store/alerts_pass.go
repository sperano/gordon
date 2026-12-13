package store

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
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

func readAlertSnapshot(ctx context.Context, tx pgx.Tx, now time.Time, label string) (AlertSnapshot, error) {
	snap := AlertSnapshot{Now: now, Open: map[string]int64{}, Closed: map[string]bool{}}
	var err error
	if snap.Pending, err = alertCauses(ctx, tx, `fired_pending > 0 OR resolved_pending ORDER BY key`); err != nil {
		return snap, err
	}
	if snap.Queued, err = alertCauses(ctx, tx, `queued_at IS NOT NULL ORDER BY queued_at, key`); err != nil {
		return snap, err
	}
	for _, c := range snap.Pending {
		if err := triageTasks(ctx, tx, label, c.Key, &snap); err != nil {
			return snap, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM alert_batches WHERE created_at > $1`,
		now.Add(-alertDay)).Scan(&snap.RunsToday); err != nil {
		return snap, err
	}
	err = tx.QueryRow(ctx, `SELECT id, coalesce(task_id, 0) FROM alert_batches ORDER BY id DESC LIMIT 1`).
		Scan(&snap.LastBatch, &snap.LastBatchTask)
	if err == pgx.ErrNoRows {
		err = nil
	}
	return snap, err
}

func alertCauses(ctx context.Context, tx pgx.Tx, where string) ([]AlertCause, error) {
	rows, err := tx.Query(ctx, `SELECT `+alertCauseColumns+` FROM alert_causes WHERE `+where+` FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanAlertCause)
}

// keyChars are the characters a cause key is made of: a description
// holds a key only where neither neighbour is one, so one key is never
// found inside a longer one (alert/A/ns/web in alert/A/ns/web-api).
const keyChars = `A-Za-z0-9._:/-`

// triageTasks records the cause's newest open triage task, and whether
// a closed one exists: the tasks carrying label whose description holds
// the key on its own.
func triageTasks(ctx context.Context, tx pgx.Tx, label, key string, snap *AlertSnapshot) error {
	rows, err := tx.Query(ctx, `SELECT t.task_key, t.status IN ('done', 'wont_do'), coalesce(t.description, '')
		FROM tasks t
		WHERE position($2 in coalesce(t.description, '')) > 0 AND t.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM task_labels l WHERE l.task_id = t.id AND l.title = $1)
		ORDER BY t.id DESC`, label, key)
	if err != nil {
		return err
	}
	holds := regexp.MustCompile(`(^|[^` + keyChars + `])` + regexp.QuoteMeta(key) + `($|[^` + keyChars + `])`)
	type found struct {
		task        int64
		closed      bool
		description string
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (found, error) {
		var f found
		err := r.Scan(&f.task, &f.closed, &f.description)
		return f, err
	})
	if err != nil {
		return err
	}
	for _, f := range all {
		switch {
		case !holds.MatchString(f.description):
		case f.closed:
			snap.Closed[key] = true
		case snap.Open[key] == 0:
			snap.Open[key] = f.task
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
	tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, body, key)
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
