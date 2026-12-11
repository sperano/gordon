package store

import "context"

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
