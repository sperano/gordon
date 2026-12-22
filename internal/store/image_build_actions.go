package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// ImageBuildInbox is the delivery key of the inbox row the image build
// actions are queued on (migration 202612132205_image_build_actions):
// no delivery, done from the start.
const ImageBuildInbox = "gordon/image-builds"

// ImageBuildFamily is the family of the image build actions.
const ImageBuildFamily = "image-build"

// ActionCancelled is the state ImageBuildActionStates reports for an
// action done as cancelled (outcome.Cancelled): never made.
const ActionCancelled = "cancelled"

// ErrNoImageBuildInbox is a database whose migrations did not add the
// image build actions' inbox row.
var ErrNoImageBuildInbox = errors.New("no image build inbox row")

// QueueImageBuildActions queues image build actions on the
// ImageBuildInbox row, each key at most once, in one transaction.
func (s *Store) QueueImageBuildActions(ctx context.Context, actions ...action.Action) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var inbox int64
		err := tx.QueryRow(ctx, `SELECT id FROM inbox WHERE delivery_key = $1`, ImageBuildInbox).Scan(&inbox)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoImageBuildInbox
		}
		if err != nil {
			return err
		}
		for _, a := range actions {
			if _, err := tx.Exec(ctx, `INSERT INTO actions
				(inbox_id, key, kind, target, value, detail, family, project, after_key)
				VALUES ($1, $2, $3, $4, $5, $6, $7, '', $8) ON CONFLICT (inbox_id, key) DO NOTHING`,
				inbox, a.Key, string(a.Kind), string(a.Target), a.Value, a.Detail, ImageBuildFamily, a.After); err != nil {
				return fmt.Errorf("queue %s: %w", a.Key, err)
			}
		}
		return nil
	})
}

// ImageBuildActionStates returns the state of each image build action
// keyed in keys that is queued: pending, running, ambiguous, done,
// failed, or ActionCancelled for one done as cancelled. A key never
// queued is absent.
func (s *Store) ImageBuildActionStates(ctx context.Context, keys []string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.key,
			CASE WHEN a.state = 'done' AND a.last_error LIKE '`+cancelledPrefix+`%' THEN $3 ELSE a.state END
		FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE i.delivery_key = $1 AND a.key = ANY($2)`, ImageBuildInbox, keys, ActionCancelled)
	if err != nil {
		return nil, err
	}
	type keyState struct{ Key, State string }
	states, err := pgx.CollectRows(rows, pgx.RowToStructByPos[keyState])
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(states))
	for _, ks := range states {
		out[ks.Key] = ks.State
	}
	return out, nil
}
