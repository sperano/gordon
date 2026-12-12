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

// runStreamColumns are a RunStreamView's header columns, in
// scanRunStream's order.
const runStreamColumns = `task_uid, run_name, vikunja_id, run::text, events, dropped, source_dropped, ended,
	created_at, updated_at`

// scanRunStream scans runStreamColumns.
func scanRunStream(r pgx.Row) (RunStreamView, error) {
	var v RunStreamView
	var run *string
	err := r.Scan(&v.TaskUID, &v.RunName, &v.VikunjaID, &run, &v.Events, &v.Dropped, &v.SourceDropped, &v.Ended,
		&v.CreatedAt, &v.UpdatedAt)
	if run != nil {
		v.Run = json.RawMessage(*run)
	}
	return v, err
}

// readRunStream reads a stream's header and attempts in tx.
func readRunStream(ctx context.Context, tx pgx.Tx, uid string) (RunStreamView, error) {
	v, err := scanRunStream(tx.QueryRow(ctx, `SELECT `+runStreamColumns+` FROM run_streams WHERE task_uid = $1`, uid))
	if errors.Is(err, pgx.ErrNoRows) {
		return RunStreamView{}, ErrNoRunStream
	}
	if err != nil {
		return RunStreamView{}, err
	}
	v.Attempts, err = readAttempts(ctx, tx, uid)
	return v, err
}

// readAttempts reads a stream's attempts in tx, by attempt id.
func readAttempts(ctx context.Context, tx pgx.Tx, uid string) ([]RunAttempt, error) {
	rows, err := tx.Query(ctx, `SELECT attempt_id, body::text FROM run_attempts WHERE task_uid = $1
		ORDER BY attempt_id`, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunAttempt, error) {
		var a RunAttempt
		var body string
		err := r.Scan(&a.ID, &body)
		a.Body = json.RawMessage(body)
		return a, err
	})
}

// TaskRunStreams reads the streams of a Vikunja task's runs, each with
// its attempts, from one snapshot: the limit most recently created,
// oldest first (ties by Task UID). Build streams (vikunja_id
// buildVikunjaID) belong to no task: task id 0 reads none.
func (s *Store) TaskRunStreams(ctx context.Context, vikunjaID int64, limit int) ([]RunStreamView, error) {
	var out []RunStreamView
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var err error
			out, err = taskRunStreams(ctx, tx, vikunjaID, limit)
			return err
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// taskRunStreams is TaskRunStreams in tx.
func taskRunStreams(ctx context.Context, tx pgx.Tx, vikunjaID int64, limit int) ([]RunStreamView, error) {
	rows, err := tx.Query(ctx, `SELECT * FROM (SELECT `+runStreamColumns+` FROM run_streams
		WHERE vikunja_id = $1 AND vikunja_id <> $3 ORDER BY created_at DESC, task_uid DESC LIMIT $2) s
		ORDER BY created_at, task_uid`, vikunjaID, limit, buildVikunjaID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunStreamView, error) {
		return scanRunStream(r)
	})
	if err != nil {
		return nil, err
	}
	return out, attachAttempts(ctx, tx, out)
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

// attachAttempts reads the attempts of streams in tx, in one query.
func attachAttempts(ctx context.Context, tx pgx.Tx, streams []RunStreamView) error {
	index := make(map[string]int, len(streams))
	uids := make([]string, len(streams))
	for i, v := range streams {
		index[v.TaskUID] = i
		uids[i] = v.TaskUID
	}
	rows, err := tx.Query(ctx, `SELECT task_uid, attempt_id, body::text FROM run_attempts
		WHERE task_uid = ANY($1) ORDER BY task_uid, attempt_id`, uids)
	if err != nil {
		return err
	}
	var uid, body string
	var a RunAttempt
	_, err = pgx.ForEachRow(rows, []any{&uid, &a.ID, &body}, func() error {
		i := index[uid]
		streams[i].Attempts = append(streams[i].Attempts, RunAttempt{ID: a.ID, Body: json.RawMessage(body)})
		return nil
	})
	return err
}
