package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ThreadKinds are the kinds of the entries that are messages on a task's
// thread: a task's comments and replies (TaskThread).
var ThreadKinds = []TranscriptKind{KindOwnerMessage, KindAgentReply, KindNotice, KindComment}

// TaskThread reads the messages (ThreadKinds) of task
// vikunjaID's transcript in transcript order: the comments (an imported
// one included) and the notices and replies Gordon
// recorded itself, not its pull requests' GitHub comments. The owner's
// notes are messages too.
func (s *Store) TaskThread(ctx context.Context, vikunjaID int64) ([]TranscriptRecord, error) {
	kinds := make([]string, len(ThreadKinds))
	for i, k := range ThreadKinds {
		kinds[i] = string(k)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+transcriptColumns+`
		FROM transcript_entries e `+reviewJoin+`
		WHERE e.vikunja_id = $1 AND e.kind = ANY($2) AND e.source <> $3
		ORDER BY `+transcriptOrder("e."), vikunjaID, kinds, string(SourceGitHub))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTranscriptRecord)
}
