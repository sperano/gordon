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
// Gordon id; ErrNoGlobalChat without one.
func (s *Store) GlobalChatTask(ctx context.Context) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM tasks WHERE origin = $1`, string(OriginGlobalChat)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoGlobalChat
	}
	return id, err
}

// projectChatFunction is the SQL function creating and reading a
// project's chat task, the one the web role may execute.
const projectChatFunction = "project_chat_task(text)"

// ProjectChatTask reads project's chat task (origin project-chat), its
// Gordon id, creating it on the first read. The caller checks project is
// a configured project with an ask Session: the store takes any name.
func (s *Store) ProjectChatTask(ctx context.Context, project string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT project_chat_task($1)`, project).Scan(&id)
	return id, err
}
