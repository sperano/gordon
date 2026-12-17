package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrNoEntry is a transcript entry id the store has no entry for.
var ErrNoEntry = errors.New("no such transcript entry")

// EntryTask is the Gordon id (TaskRow.Key) of the task whose transcript
// holds entry id; ErrNoEntry when there is no such entry.
func (s *Store) EntryTask(ctx context.Context, id int64) (int64, error) {
	var task int64
	err := s.pool.QueryRow(ctx, `SELECT vikunja_id FROM transcript_entries WHERE id = $1`, id).Scan(&task)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoEntry
	}
	return task, err
}

// EntriesByKey reads the transcript entries recorded under keys, in
// recording order: what became of the commands the keys name.
func (s *Store) EntriesByKey(ctx context.Context, keys []string) ([]TranscriptRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+transcriptColumns+`
		FROM transcript_entries e `+reviewJoin+` WHERE e.key = ANY($1) ORDER BY e.id`, keys)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTranscriptRecord)
}
