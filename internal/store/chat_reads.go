package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotChat refuses a chat read mark on a task that is no chat task.
var ErrNotChat = errors.New("the task is no chat")

// UnreadChat is a chat task (the global chat's or a project's) with
// agent replies the owner has not read on its page yet: past its
// chat_reads mark, or every one when it has none.
type UnreadChat struct {
	// Task is the chat task's Gordon id.
	Task    int64
	Origin  TaskOrigin
	Project string
	Title   string
	// Unread counts the replies past the mark.
	Unread int
	// LastReplyAt is when the newest of them was recorded.
	LastReplyAt time.Time
}

// unreadChatsRead reads the chats with an agent reply past their read
// mark, the most recent reply first, at most $3.
const unreadChatsRead = `SELECT t.id, t.origin, t.project, t.title, count(*)::int, max(e.at)
	FROM tasks t JOIN transcript_entries e ON e.task_key = t.id
		LEFT JOIN chat_reads r ON r.task_id = t.id
	WHERE t.origin IN ` + chatOrigins + ` AND t.deleted_at IS NULL
		AND e.source = $1 AND e.kind = $2 AND e.id > coalesce(r.read_through, 0)
	GROUP BY t.id
	ORDER BY max(e.at) DESC, t.id
	LIMIT $3`

// UnreadChats reads the chats with agent replies the owner has not
// read, the one with the most recent reply first, at most limit.
func (s *Store) UnreadChats(ctx context.Context, limit int) ([]UnreadChat, error) {
	rows, err := s.pool.Query(ctx, unreadChatsRead, string(SourceGordon), string(KindAgentReply), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UnreadChat, error) {
		var c UnreadChat
		var origin string
		err := r.Scan(&c.Task, &origin, &c.Project, &c.Title, &c.Unread, &c.LastReplyAt)
		c.Origin = TaskOrigin(origin)
		return c, err
	})
}

// markChatRead moves chat $1's read mark to entry $2, bounded by the
// chat's last entry so a mark past it cannot hide the replies to come,
// and never back; a task that is no chat inserts nothing.
const markChatRead = `INSERT INTO chat_reads (task_id, read_through)
	SELECT t.id, least($2::bigint, coalesce((SELECT max(e.id) FROM transcript_entries e WHERE e.task_key = t.id), 0))
	FROM tasks t WHERE t.id = $1 AND t.origin IN ` + chatOrigins + `
	ON CONFLICT (task_id) DO UPDATE SET read_through = EXCLUDED.read_through, read_at = now()
		WHERE chat_reads.read_through < EXCLUDED.read_through
	RETURNING true`

// MarkChatRead marks chat task's replies read up to transcript entry
// upTo (a mark never moves back, nor past the chat's last entry), and
// reports whether the mark moved. ErrNotChat when task is no chat task.
func (s *Store) MarkChatRead(ctx context.Context, task, upTo int64) (bool, error) {
	var moved bool
	err := s.pool.QueryRow(ctx, markChatRead, task, upTo).Scan(&moved)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err := s.isChatTask(ctx, task); err != nil {
		return false, err
	}
	return false, nil
}

// isChatTask is nil when task is a chat task, ErrNotChat otherwise.
func (s *Store) isChatTask(ctx context.Context, task int64) error {
	var chat bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE id = $1 AND origin IN `+chatOrigins+`)`,
		task).Scan(&chat)
	if err != nil {
		return err
	}
	if !chat {
		return ErrNotChat
	}
	return nil
}
