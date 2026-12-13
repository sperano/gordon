package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// RecordAskReply appends an ask-lane reply to its task's transcript, at
// the time of the write, under the task's transcript lock (migration v2
// 0004). An entry whose key is recorded already adds nothing, so a reply
// recorded before a lost answer is never recorded twice.
func (s *Store) RecordAskReply(ctx context.Context, e TranscriptEntry) error {
	return s.RecordKeyedEntry(ctx, e)
}

// RecordKeyedEntry appends e to its task's transcript outside a
// decision, at the time of the write, under the task's transcript lock:
// an entry whose key is recorded already adds nothing.
func (s *Store) RecordKeyedEntry(ctx context.Context, e TranscriptEntry) error {
	_, err := s.AddKeyedEntry(ctx, e)
	return err
}

// AddKeyedEntry is RecordKeyedEntry reporting whether e was added:
// false when an entry of its key was recorded already (by this caller
// earlier or by another replica).
func (s *Store) AddKeyedEntry(ctx context.Context, e TranscriptEntry) (bool, error) {
	e = withoutNUL(e)
	added := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, e.TaskID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, ref, body, key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (key) DO NOTHING`,
			e.TaskID, string(e.Source), string(e.Kind), e.Author, e.Detail, e.Ref, e.Body, e.Key)
		added = err == nil && tag.RowsAffected() == 1
		return err
	})
	return added && err == nil, err
}

// TranscriptKeyRecorded reports whether a transcript entry of that key
// is recorded.
func (s *Store) TranscriptKeyRecorded(ctx context.Context, key string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transcript_entries WHERE key = $1)`, key).Scan(&ok)
	return ok, err
}
