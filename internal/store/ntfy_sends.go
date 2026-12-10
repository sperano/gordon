package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// NtfyOutcome is what became of an ntfy send (ntfy_sends.outcome).
type NtfyOutcome string

const (
	// NtfyPending is a send reserved whose outcome is unknown: it may
	// have reached ntfy.
	NtfyPending NtfyOutcome = "pending"
	// NtfyFailed is a send ntfy did not take, which a later one retries.
	NtfyFailed    NtfyOutcome = "failed"
	NtfyDelivered NtfyOutcome = "delivered"
)

// NtfySend is one send of a head of a task's pull request.
type NtfySend struct {
	Attempt int
	Outcome NtfyOutcome
}

// NtfySends are the sends of head sha on Vikunja task task, by attempt.
func (s *Store) NtfySends(ctx context.Context, task int64, sha string) ([]NtfySend, error) {
	rows, err := s.pool.Query(ctx, `SELECT attempt, outcome FROM ntfy_sends
		WHERE vikunja_id = $1 AND head_sha = $2 ORDER BY attempt`, task, sha)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NtfySend, error) {
		var n NtfySend
		err := r.Scan(&n.Attempt, (*string)(&n.Outcome))
		return n, err
	})
}

// NtfyDelivered reports whether head sha of Vikunja task task was
// delivered to ntfy.
func (s *Store) NtfyDelivered(ctx context.Context, task int64, sha string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ntfy_sends
		WHERE vikunja_id = $1 AND head_sha = $2 AND outcome = $3)`, task, sha, string(NtfyDelivered)).Scan(&ok)
	return ok, err
}

// ReserveNtfySend records send attempt of head sha on Vikunja task task
// as pending, before it is made; an attempt reserved already is an
// error, so two senders never share one.
func (s *Store) ReserveNtfySend(ctx context.Context, task int64, sha string, attempt int) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO ntfy_sends (vikunja_id, head_sha, attempt) VALUES ($1, $2, $3)`,
		task, sha, attempt)
	return err
}

// ErrNoNtfySend is an outcome recorded for a send never reserved.
var ErrNoNtfySend = errors.New("no such ntfy send reserved")

// SetNtfyOutcome records the outcome of a reserved send.
func (s *Store) SetNtfyOutcome(ctx context.Context, task int64, sha string, attempt int, o NtfyOutcome) error {
	tag, err := s.pool.Exec(ctx, `UPDATE ntfy_sends SET outcome = $4, updated_at = now()
		WHERE vikunja_id = $1 AND head_sha = $2 AND attempt = $3`, task, sha, attempt, string(o))
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNoNtfySend
	}
	return err
}
