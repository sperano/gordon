package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrNoGlobalChat is a read of the global chat task where it has no row:
// the database is older than its migration.
var ErrNoGlobalChat = errors.New("the global chat task has no row")

// GlobalChatTask reads the global chat task (origin global-chat): its
// Gordon id and its task key; ErrNoGlobalChat without one.
func (s *Store) GlobalChatTask(ctx context.Context) (id, key int64, err error) {
	err = s.pool.QueryRow(ctx, `SELECT id, task_key FROM tasks WHERE origin = $1`, string(OriginGlobalChat)).
		Scan(&id, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, ErrNoGlobalChat
	}
	return id, key, err
}
