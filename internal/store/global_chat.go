package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// GlobalChatRole is who wrote an entry in Gordon's one global conversation.
type GlobalChatRole string

const (
	GlobalChatOwner     GlobalChatRole = "owner"
	GlobalChatAssistant GlobalChatRole = "assistant"
)

// ErrNoGlobalChat is a read of the global chat task where it has no row:
// the database is older than its migration.
var ErrNoGlobalChat = errors.New("the global chat task has no row")

// GlobalChatEntry is one message of the global conversation, as the
// /v2/chat API gives it: an owner message or an agent reply of the
// global chat task's transcript.
type GlobalChatEntry struct {
	ID     int64          `json:"id"`
	At     time.Time      `json:"at"`
	Role   GlobalChatRole `json:"role"`
	Author string         `json:"author,omitempty"`
	Body   string         `json:"body"`
	Key    string         `json:"-"`
}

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

// globalChatMessages selects the global chat task's owner messages and
// agent replies, by transcript entry id, as GlobalChatEntry columns.
const globalChatMessages = `SELECT e.id, e.at,
		CASE e.kind WHEN 'owner_message' THEN 'owner' ELSE 'assistant' END, e.author, e.body, coalesce(e.key, '')
	FROM transcript_entries e JOIN tasks t ON t.task_key = e.vikunja_id
	WHERE t.origin = 'global-chat' AND e.kind IN ('owner_message', 'agent_reply')`

// GlobalChatEntries reads the global chat task's messages after
// transcript entry id after, oldest first, up to limit; a negative after
// reads the latest limit messages, oldest first.
func (s *Store) GlobalChatEntries(ctx context.Context, after int64, limit int) ([]GlobalChatEntry, error) {
	query := globalChatMessages + ` AND e.id > $1 ORDER BY e.id LIMIT $2`
	args := []any{after, limit}
	if after < 0 {
		query = `SELECT * FROM (` + globalChatMessages + ` ORDER BY e.id DESC LIMIT $1) recent ORDER BY id`
		args = []any{limit}
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GlobalChatEntry{}
	for rows.Next() {
		var e GlobalChatEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Role, &e.Author, &e.Body, &e.Key); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
