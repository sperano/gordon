package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ErrNotLiveRun refuses a message read by a run that is not a live run
// of the token's task: no run of that task has the name, it is not a
// task responder, its Task is not created yet, it finished, or its
// current generation is another.
var ErrNotLiveRun = errors.New("not a live run of this task")

// MaxDeliveries bounds the deliveries one read answers; a run reads the
// rest after the last one.
const MaxDeliveries = 32

// DeliveredEvent is the run event of a follow-up delivered into the
// run answering its task (detail of its transcript entry).
const DeliveredEvent = "delivered"

// LiveRun is the run a pod asks for its messages from: a task responder
// whose Task is created and not finished, in its current generation.
type LiveRun struct {
	Name    string
	InboxID int64
	TaskID  int64
	Profile profile.Resolved
}

// Waiting is a run of a task, other than the live run, that still
// answers it: what a delivery decides from, the earliest generation
// first.
type Waiting struct {
	Name    string
	InboxID int64
	Family  run.Family
	Variant string
	Profile profile.Resolved
	// State is the run's state (RunSubmitting, active or RunFinished).
	State string
	// Queued reports a submitting run whose submission is still to run
	// (Responder.Queued).
	Queued bool
	// FollowUp reports an owner's message the run answers (a Vikunja
	// comment's or a Gordon message's follow-up).
	FollowUp bool
	// Found reports the owner's message read from the transcript (the
	// entry keyed by the run's request): Source, Ref and Body.
	Found  bool
	Source TranscriptSource
	Ref    string
	Body   string
}

// InjectedMessage is a follow-up delivered into a live run.
type InjectedMessage struct {
	ID          int64
	QueuedRun   string
	Source      TranscriptSource
	Ref         string
	Body        string
	DeliveredAt time.Time
}

// TaskInbound reads the live run named name in generation inboxID of
// Vikunja task task, and the task's other runs still answering it
// (unfinished), the earliest generation first. ErrNotLiveRun when that
// run is not live.
func (s *Store) TaskInbound(ctx context.Context, task int64, name string, inboxID int64) (LiveRun, []Waiting, error) {
	live := LiveRun{Name: name, InboxID: inboxID, TaskID: task}
	err := s.pool.QueryRow(ctx, `SELECT profile FROM runs
		WHERE name = $1 AND inbox_id = $2 AND identity->>'task_id' = $3 AND state = '`+runActive+`'
			AND family = ANY($4)`, name, inboxID, strconv.FormatInt(task, 10), taskFamilies()).Scan(&live.Profile)
	if errors.Is(err, pgx.ErrNoRows) {
		return LiveRun{}, nil, ErrNotLiveRun
	}
	if err != nil {
		return LiveRun{}, nil, err
	}
	waiting, err := s.waiting(ctx, task, name)
	return live, waiting, err
}

// waiting lists task's unfinished responders but except, with the
// owner's message each answers.
func (s *Store) waiting(ctx context.Context, task int64, except string) ([]Waiting, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.name, r.inbox_id, r.family, coalesce(r.identity->>'variant', ''),
			r.profile, r.state,
			r.state = '`+runSubmitting+`' AND EXISTS (
				SELECT 1 FROM actions a WHERE a.inbox_id = r.inbox_id AND a.key = $4 || r.name
					AND a.state IN ('`+ActionPending+`', '`+ActionRunning+`', '`+ActionAmbiguous+`')),
			coalesce((r.identity->>'comment_id')::bigint, 0) <> 0 OR coalesce((r.identity->>'message_id')::bigint, 0) <> 0,
			e.id IS NOT NULL, coalesce(e.source, ''), coalesce(e.ref, ''), coalesce(e.body, '')
		FROM runs r
		LEFT JOIN transcript_entries e ON e.key = r.request_key AND e.kind = '`+string(KindOwnerMessage)+`'
			AND e.vikunja_id = $5
		WHERE r.identity->>'task_id' = $1 AND r.family = ANY($2) AND r.name <> $3 AND r.state <> '`+runFinished+`'
		ORDER BY r.inbox_id, r.name`, strconv.FormatInt(task, 10), taskFamilies(), except, submitKeyPrefix(), task)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Waiting, error) {
		var w Waiting
		err := r.Scan(&w.Name, &w.InboxID, &w.Family, &w.Variant, &w.Profile, &w.State, &w.Queued, &w.FollowUp,
			&w.Found, &w.Source, &w.Ref, &w.Body)
		return w, err
	})
}

// DeliverMessages delivers msgs, in order, into live: each run still
// submitting in its generation is finished (its submission cancelled,
// so it never starts), its message recorded as live's delivery and a
// delivered run event added to the task's transcript, all in one
// transaction. A run no longer submitting (retracted meanwhile) is
// skipped. The caller holds the admission lock and checked that no Task
// of these runs exists.
func (s *Store) DeliverMessages(ctx context.Context, live LiveRun, msgs []Waiting) error {
	if len(msgs) == 0 {
		return nil
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, m := range msgs {
			if err := deliver(ctx, tx, live, m); err != nil {
				return fmt.Errorf("deliver %s into %s: %w", m.Name, live.Name, err)
			}
		}
		return nil
	})
}

// deliver delivers m into live in tx.
func deliver(ctx context.Context, tx pgx.Tx, live LiveRun, m Waiting) error {
	tag, err := tx.Exec(ctx, `UPDATE runs SET state = '`+runFinished+`', updated_at = now(),
			phase = CASE WHEN task_exists THEN phase ELSE '`+PhaseCancelled+`' END
		WHERE name = $1 AND inbox_id = $2 AND state = '`+runSubmitting+`'`, m.Name, m.InboxID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if err := cancelSubmission(ctx, tx, m.Name, m.InboxID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO run_deliveries
			(run_name, inbox_id, vikunja_id, queued_run, queued_inbox, source, ref, body)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (queued_run, queued_inbox) DO NOTHING`,
		live.Name, live.InboxID, live.TaskID, m.Name, m.InboxID, string(m.Source), m.Ref, m.Body); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, live.TaskID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, ref, body, key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (key) DO NOTHING`,
		live.TaskID, string(SourceGordon), string(KindRunEvent), m.Variant, DeliveredEvent, m.Name, live.Name,
		fmt.Sprintf("run/%s/%d/%s", m.Name, m.InboxID, DeliveredEvent))
	return err
}

// Deliveries lists the messages delivered into run name's generation
// inboxID after delivery id after, oldest first, at most MaxDeliveries.
func (s *Store) Deliveries(ctx context.Context, name string, inboxID, after int64) ([]InjectedMessage, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, queued_run, source, ref, body, delivered_at FROM run_deliveries
		WHERE run_name = $1 AND inbox_id = $2 AND id > $3 ORDER BY id LIMIT $4`, name, inboxID, after, MaxDeliveries)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (InjectedMessage, error) {
		var d InjectedMessage
		err := r.Scan(&d.ID, &d.QueuedRun, &d.Source, &d.Ref, &d.Body, &d.DeliveredAt)
		return d, err
	})
}

// taskFamilies are run.TaskFamilies' names.
func taskFamilies() []string { return familyNames(run.TaskFamilies) }

// familyNames are families' names, for a query on the runs' family
// column.
func familyNames(families []run.Family) []string {
	out := make([]string, 0, len(families))
	for _, f := range families {
		out = append(out, string(f))
	}
	return out
}
