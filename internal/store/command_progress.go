package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// CommandProgress is how far a command got, past its decision too: its
// inbox row's CommandStatus (its note cut to maxFailureLength
// characters), and the actions its decision queued: those
// not made yet (pending, running or ambiguous: OpenActions) and those
// Gordon gave up on (dead-lettered, or cancelled behind one:
// FailedActions), Failure the first of these by id's last error, cut to
// maxFailureLength characters.
type CommandProgress struct {
	DeliveryKey string
	CommandStatus
	OpenActions   int
	FailedActions int
	Failure       string
}

// CommandProgress reads the first stored (by inbox id) of the inbox rows
// under deliveryKeys with its actions; ok is false when none is stored.
func (s *Store) CommandProgress(ctx context.Context, deliveryKeys []string) (p CommandProgress, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT i.delivery_key, i.state, left(i.last_error, $5),
			count(a.id) FILTER (WHERE a.state IN ($2, $3, $4)),
			count(a.id) FILTER (WHERE `+failedAction+`),
			coalesce(left((array_agg(a.last_error ORDER BY a.id) FILTER (WHERE `+failedAction+`))[1], $5), '')
		FROM inbox i LEFT JOIN actions a ON a.inbox_id = i.id
		WHERE i.delivery_key = ANY($1)
		GROUP BY i.id ORDER BY i.id LIMIT 1`,
		deliveryKeys, ActionPending, ActionRunning, ActionAmbiguous, maxFailureLength).
		Scan(&p.DeliveryKey, &p.State, &p.Note, &p.OpenActions, &p.FailedActions, &p.Failure)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommandProgress{}, false, nil
	}
	return p, err == nil, err
}

// failedAction is the condition of an action Gordon gave up on: dead-
// lettered, or done as cancelled (its run stopped, or the action it
// waited for failed).
const failedAction = `(a.state = '` + ActionFailed + `' OR (a.state = '` + ActionDone +
	`' AND a.last_error LIKE '` + cancelledPrefix + `%'))`
