package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// TranscriptSource is where a transcript entry came from.
type TranscriptSource string

const (
	SourceVikunja TranscriptSource = "vikunja"
	SourceGitHub  TranscriptSource = "github"
	// SourceGordon is an event Gordon recorded itself: a run's or a
	// subtask's (the transcript triggers of migration v2 0004).
	SourceGordon TranscriptSource = "gordon"
)

// TranscriptKind is what a transcript entry is.
type TranscriptKind string

const (
	// KindTaskCreated is the task's creation: detail its title, body
	// its description.
	KindTaskCreated   TranscriptKind = "task_created"
	KindOwnerMessage  TranscriptKind = "owner_message"
	KindAgentReply    TranscriptKind = "agent_reply"
	KindNotice        TranscriptKind = "notice"
	KindComment       TranscriptKind = "comment"
	KindReviewVerdict TranscriptKind = "review_verdict"
	KindPREvent       TranscriptKind = "pr_event"
	KindRunEvent      TranscriptKind = "run_event"
	KindSubtaskEvent  TranscriptKind = "subtask_event"
)

// PRLink ties an agent pull request to its Vikunja task, so a later
// comment on it, whose delivery names no head branch, finds the task.
type PRLink struct {
	Repository string
	Number     int
	TaskID     int64
}

// TranscriptEntry is one message a delivery adds to a task's transcript.
type TranscriptEntry struct {
	// TaskID is the Vikunja task; 0 finds it through the PRLink of
	// Repository and Number, and an entry neither finds is dropped.
	TaskID     int64
	Repository string
	Number     int
	// Key deduplicates a redelivery or a reconciler resend.
	Key    string
	Source TranscriptSource
	Kind   TranscriptKind
	Author string
	Detail string
	Ref    string
	Body   string
}

// Transcript is what one delivery adds: its pull request links (recorded
// first) and its entries, at the delivery's received time.
type Transcript struct {
	Links   []PRLink
	Entries []TranscriptEntry
}

// recordTranscript writes t in the decision's transaction. A link already
// recorded keeps its task (a pull request's head branch never changes);
// an entry whose key is recorded is a resend and adds nothing.
func recordTranscript(ctx context.Context, tx pgx.Tx, inboxID int64, t Transcript) error {
	for _, l := range t.Links {
		if _, err := tx.Exec(ctx, `INSERT INTO task_pull_requests (repository, number, vikunja_id)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, l.Repository, l.Number, l.TaskID); err != nil {
			return err
		}
	}
	for _, e := range t.Entries {
		if _, err := tx.Exec(ctx, `INSERT INTO transcript_entries
				(vikunja_id, at, source, kind, author, detail, ref, body, key)
			SELECT task, i.received_at, $5, $6, $7, $8, $9, $10, $11
			FROM inbox i, coalesce(nullif($2::bigint, 0),
				(SELECT vikunja_id FROM task_pull_requests WHERE repository = $3 AND number = $4)) AS task
			WHERE i.id = $1 AND task IS NOT NULL
			ON CONFLICT (key) DO NOTHING`,
			inboxID, e.TaskID, e.Repository, e.Number, string(e.Source), string(e.Kind),
			e.Author, e.Detail, e.Ref, e.Body, e.Key); err != nil {
			return err
		}
	}
	return nil
}

// TranscriptRecord is a recorded transcript entry.
type TranscriptRecord struct {
	ID     int64
	At     time.Time
	Source TranscriptSource
	Kind   TranscriptKind
	Author string
	Detail string
	Ref    string
	Body   string
}

// ErrNoTask is a task id the store has no row for.
var ErrNoTask = errors.New("no such task")

// TaskTranscript reads up to limit entries of the task whose Gordon id is
// id, oldest first (received or recorded time, then id), starting after
// the entry after (0: from the first). It also returns the task's
// Vikunja id; ErrNoTask when there is no such task.
func (s *Store) TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []TranscriptRecord, error) {
	var vikunja int64
	err := s.pool.QueryRow(ctx, `SELECT vikunja_id FROM tasks WHERE id = $1`, id).Scan(&vikunja)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, ErrNoTask
	}
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT e.id, e.at, e.source, e.kind, e.author, e.detail, e.ref, e.body
		FROM transcript_entries e
		WHERE e.vikunja_id = $1 AND ($2 = 0 OR (e.at, e.id) >
			(SELECT a.at, a.id FROM transcript_entries a WHERE a.id = $2 AND a.vikunja_id = $1))
		ORDER BY e.at, e.id LIMIT $3`, vikunja, after, limit)
	if err != nil {
		return 0, nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TranscriptRecord, error) {
		var e TranscriptRecord
		var source, kind string
		err := r.Scan(&e.ID, &e.At, &source, &kind, &e.Author, &e.Detail, &e.Ref, &e.Body)
		e.Source, e.Kind = TranscriptSource(source), TranscriptKind(kind)
		return e, err
	})
	return vikunja, out, err
}
