package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNoRunStream is a Task UID whose stream the store does not hold
// (never followed, or past its retention).
var ErrNoRunStream = errors.New("no such run stream")

// RunStreamView is a stored stream as a reader sees it: its run and
// task, Lucarne's last Run, every attempt's latest state, the counts
// and why it ended ("" while it is followed).
type RunStreamView struct {
	TaskUID       string
	RunName       string
	VikunjaID     int64
	Run           json.RawMessage
	Attempts      []RunAttempt
	Events        int
	Dropped       int64
	SourceDropped int64
	Ended         string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// StoredRunEvent is a stored event with its position in the stream.
type StoredRunEvent struct {
	Pos int64
	RunEvent
}

// RunStreamOf reads a stream by Task UID, its header and attempts from
// one snapshot; ErrNoRunStream when there is none.
func (s *Store) RunStreamOf(ctx context.Context, uid string) (RunStreamView, error) {
	var v RunStreamView
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var err error
			v, err = readRunStream(ctx, tx, uid)
			return err
		})
	if err != nil {
		return RunStreamView{}, err
	}
	return v, nil
}

// readRunStream reads a stream's header and attempts in tx.
func readRunStream(ctx context.Context, tx pgx.Tx, uid string) (RunStreamView, error) {
	v := RunStreamView{TaskUID: uid}
	var run []byte
	err := tx.QueryRow(ctx, `SELECT run_name, vikunja_id, run, events, dropped, source_dropped, ended,
			created_at, updated_at
		FROM run_streams WHERE task_uid = $1`, uid).Scan(&v.RunName, &v.VikunjaID, &run, &v.Events, &v.Dropped,
		&v.SourceDropped, &v.Ended, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RunStreamView{}, ErrNoRunStream
	}
	if err != nil {
		return RunStreamView{}, err
	}
	v.Run = run
	rows, err := tx.Query(ctx, `SELECT attempt_id, body::text FROM run_attempts WHERE task_uid = $1
		ORDER BY attempt_id`, uid)
	if err != nil {
		return RunStreamView{}, err
	}
	v.Attempts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunAttempt, error) {
		var a RunAttempt
		var body string
		err := r.Scan(&a.ID, &body)
		a.Body = json.RawMessage(body)
		return a, err
	})
	return v, err
}

// RunEvents reads at most limit of a stream's events stored after
// position after (0: from the first), in stream order.
func (s *Store) RunEvents(ctx context.Context, uid string, after int64, limit int) ([]StoredRunEvent, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, event_id, kind, attempt, body::text FROM run_events
		WHERE task_uid = $1 AND id > $2 ORDER BY id LIMIT $3`, uid, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoredRunEvent, error) {
		var e StoredRunEvent
		var body string
		err := r.Scan(&e.Pos, &e.ID, &e.Kind, &e.Attempt, &body)
		e.Body = json.RawMessage(body)
		return e, err
	})
}
