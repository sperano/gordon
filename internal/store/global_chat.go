package store

import (
	"context"
	"time"
)

// GlobalChatRole is who wrote an entry in Gordon's one global conversation.
type GlobalChatRole string

const (
	GlobalChatOwner     GlobalChatRole = "owner"
	GlobalChatAssistant GlobalChatRole = "assistant"
)

// GlobalChatEntry is one persisted global conversation message.
type GlobalChatEntry struct {
	ID     int64          `json:"id"`
	At     time.Time      `json:"at"`
	Role   GlobalChatRole `json:"role"`
	Author string         `json:"author,omitempty"`
	Body   string         `json:"body"`
	Key    string         `json:"-"`
}

// GlobalChatEntries reads entries after id, oldest first, up to limit.
func (s *Store) GlobalChatEntries(ctx context.Context, after int64, limit int) ([]GlobalChatEntry, error) {
	query := `SELECT id, at, role, author, body, key
		FROM global_chat_entries WHERE id > $1 ORDER BY id LIMIT $2`
	args := []any{after, limit}
	if after < 0 {
		query = `SELECT id, at, role, author, body, key FROM
			(SELECT id, at, role, author, body, key FROM global_chat_entries ORDER BY id DESC LIMIT $1) recent
			ORDER BY id`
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

// RecordGlobalChatEntry records e once by key.
func (s *Store) RecordGlobalChatEntry(ctx context.Context, e GlobalChatEntry) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO global_chat_entries (role, author, body, key)
		VALUES ($1, $2, $3, $4) ON CONFLICT (key) DO NOTHING`, e.Role, e.Author, e.Body, e.Key)
	return err
}

// GlobalChatKeyRecorded reports whether an entry under key exists.
func (s *Store) GlobalChatKeyRecorded(ctx context.Context, key string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM global_chat_entries WHERE key = $1)`, key).Scan(&ok)
	return ok, err
}
