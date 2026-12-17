package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
)

// RecordAskReply appends an ask-lane reply to its task's transcript, at
// the time of the write, under the task's transcript lock (migration v2
// 0004). An entry whose key is recorded already adds nothing, so a reply
// recorded before a lost answer is never recorded twice. then, when not
// nil, is the status change the reply makes (an ask task answered waits
// on the owner), written in the same transaction and only with the
// entry: a reply recorded already changes no status again. The task row
// is locked before the transcript lock, the order every writer takes
// them in.
func (s *Store) RecordAskReply(ctx context.Context, e TranscriptEntry, then *route.StatusChange) error {
	e = withoutNUL(e)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if then != nil {
			if err := lockTaskRow(ctx, tx, then.TaskID); err != nil {
				return err
			}
		}
		added, err := addKeyedEntry(ctx, tx, e)
		if err != nil || !added || then == nil {
			return err
		}
		_, err = changeStatus(ctx, tx, route.Decision{StatusChange: then})
		return err
	})
}

// ChangeTaskStatus writes a status change no decision carries (an ask
// task's ask under way).
func (s *Store) ChangeTaskStatus(ctx context.Context, c route.StatusChange) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := changeStatus(ctx, tx, route.Decision{StatusChange: &c})
		return err
	})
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
		var err error
		added, err = addKeyedEntry(ctx, tx, e)
		return err
	})
	return added && err == nil, err
}

// addKeyedEntry inserts e under its task's transcript lock, reporting
// whether it was added.
func addKeyedEntry(ctx context.Context, tx pgx.Tx, e TranscriptEntry) (bool, error) {
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, e.TaskID); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, ref, body, key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (key) DO NOTHING`,
		e.TaskID, string(e.Source), string(e.Kind), e.Author, e.Detail, e.Ref, e.Body, e.Key)
	return err == nil && tag.RowsAffected() == 1, err
}

// TranscriptKeyRecorded reports whether a transcript entry of that key
// is recorded.
func (s *Store) TranscriptKeyRecorded(ctx context.Context, key string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transcript_entries WHERE key = $1)`, key).Scan(&ok)
	return ok, err
}
