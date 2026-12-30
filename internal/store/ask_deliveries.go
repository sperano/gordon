package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
)

// AskUploadGrace is how long after its reply an ask's token still
// reaches the session store's ask routes: the Session uploads the task's
// conversation once the turn's result reached its runtime, by when Gordon
// may have recorded the reply already. The MCP server takes no grace.
const AskUploadGrace = 10 * time.Minute

// AskDelivery is an ask the worker delivers to its Session
// (ask_deliveries): Key its reply key (asklane.ReplyKey), TaskID its
// task's Gordon id, Request its request key (the ask command's key),
// Session the Session's name, Variant the Session's agent variant and
// Planning whether it is a planning request (route.AskSpec.PlanRequest).
type AskDelivery struct {
	Key      string
	TaskID   int64
	Request  string
	Session  string
	Variant  string
	Planning bool
}

// AskTokenClaim is what an ask token tied to its ask names: its task,
// the ask's request key and its agent ("" when the token names none,
// which any of the ask's Sessions matches).
type AskTokenClaim struct {
	Task    int64
	Request string
	Agent   string
}

// MarkAskDelivered records that ask d is delivered to its Session: from
// then until its reply, its token is accepted. A row recorded already
// (a retried attempt) is left as it is, its answer included.
func (s *Store) MarkAskDelivered(ctx context.Context, d AskDelivery) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO ask_deliveries (key, task_key, request, session, variant, planning)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (key) DO NOTHING`,
		d.Key, d.TaskID, d.Request, d.Session, d.Variant, d.Planning)
	return err
}

// answerAskDelivery marks the delivery of reply key key answered, in
// the transaction recording the reply; the first answer stays.
func answerAskDelivery(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, `UPDATE ask_deliveries SET answered_at = now()
		WHERE key = $1 AND answered_at IS NULL`, key)
	return err
}

// deleteFailedAskDelivery deletes the delivery of the dead-lettered
// action id when it is an ask, in the transaction that fails it: no
// reply will come, and its token dies with it. The delivery's key is the
// reply's (deleteFailedAskDraft).
func deleteFailedAskDelivery(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM ask_deliveries d USING actions a
		WHERE a.id = $1 AND a.kind = $2
			AND d.key = 'ask/' || split_part(a.target, '/', 3) || '/' || a.value`,
		id, string(action.AskSession))
	return err
}

// AskTokenLive reports whether an ask token claiming c is accepted: an
// ask on c.Task under request key c.Request, of a Session whose variant
// is c.Agent (any, for ""), is delivered and its reply not recorded, or
// recorded less than grace ago (0: not at all).
func (s *Store) AskTokenLive(ctx context.Context, c AskTokenClaim, grace time.Duration) (bool, error) {
	var live bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ask_deliveries
		WHERE task_key = $1 AND request = $2 AND ($3 = '' OR variant = $3)
			AND (answered_at IS NULL OR answered_at > now() - make_interval(secs => $4)))`,
		c.Task, c.Request, c.Agent, grace.Seconds()).Scan(&live)
	return live, err
}

// OpenAskDeliveries are the deliveries of the asks on Gordon task task
// under request key request to one of sessions that are not answered,
// by Session name (bytewise).
func (s *Store) OpenAskDeliveries(ctx context.Context, task int64, request string,
	sessions []string) ([]AskDelivery, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, task_key, request, session, variant, planning FROM ask_deliveries
		WHERE task_key = $1 AND request = $2 AND session = ANY($3) AND answered_at IS NULL
		ORDER BY session COLLATE "C"`, task, request, sessions)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AskDelivery, error) {
		var d AskDelivery
		err := r.Scan(&d.Key, &d.TaskID, &d.Request, &d.Session, &d.Variant, &d.Planning)
		return d, err
	})
}

// PruneAskDeliveries deletes the deliveries answered more than grace
// ago, whose tokens nothing accepts any more.
func (s *Store) PruneAskDeliveries(ctx context.Context, grace time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM ask_deliveries
		WHERE answered_at < now() - make_interval(secs => $1)`, grace.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
