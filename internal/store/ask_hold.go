package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// AskHoldKeyPrefix starts the transcript keys of an ask's hold notices:
// ask-held/<session>/<action value>/<n> for the n-th reason the ask was
// held back for, and .../delivered once it reached its Session.
const AskHoldKeyPrefix = "ask-held/"

// AskHoldKey is the key prefix of the hold notices of the ask-session
// action to Session session with value, ending in a slash.
func AskHoldKey(session, value string) string {
	return AskHoldKeyPrefix + session + "/" + value + "/"
}

// LastKeyedEntry is the latest entry of task's transcript whose key
// starts with prefix (its key and body only); the zero entry when it has
// none.
func (s *Store) LastKeyedEntry(ctx context.Context, task int64, prefix string) (TranscriptEntry, error) {
	e := TranscriptEntry{TaskID: task}
	err := s.pool.QueryRow(ctx, `SELECT key, body FROM transcript_entries
		WHERE vikunja_id = $1 AND left(key, length($2)) = $2 ORDER BY id DESC LIMIT 1`, task, prefix).
		Scan(&e.Key, &e.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return TranscriptEntry{}, nil
	}
	return e, err
}
