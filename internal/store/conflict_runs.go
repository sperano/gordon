package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// RunsInFlight counts the runs of family not finished and the pending
// inbox rows whose delivery key starts with deliveryPrefix: the runs
// started, and those queued that may start one once decided (a
// synthetic delivery not decided yet, or retried).
func (s *Store) RunsInFlight(ctx context.Context, family, deliveryPrefix string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM runs WHERE family = $1 AND state <> 'finished') +
		(SELECT count(*) FROM inbox WHERE state = 'pending' AND starts_with(delivery_key, $2))`,
		family, deliveryPrefix).Scan(&n)
	return n, err
}

// DeliveriesStored are the keys among keys that the inbox holds,
// whatever their state.
func (s *Store) DeliveriesStored(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT delivery_key FROM inbox WHERE delivery_key = ANY($1)`, keys)
	if err != nil {
		return nil, err
	}
	stored, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(stored))
	for _, k := range stored {
		out[k] = true
	}
	return out, nil
}
