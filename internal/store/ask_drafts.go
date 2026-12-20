package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
)

// AskDraft is an ask's reply while its turn still runs (ask_drafts): the
// text its Session streamed so far, under the reply's transcript key.
type AskDraft struct {
	TaskID int64
	Key    string
	Author string
	Body   string
	At     time.Time
}

// SaveAskDraft replaces the draft of d.Key with d (its NUL characters
// dropped), unless the reply of that key is recorded already: a late
// write never brings back the draft of an answered ask.
func (s *Store) SaveAskDraft(ctx context.Context, d AskDraft) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO ask_drafts (key, task_key, author, body, updated_at)
		SELECT $1, $2, $3, $4, now()
		WHERE NOT EXISTS (SELECT 1 FROM transcript_entries WHERE key = $1)
		ON CONFLICT (key) DO UPDATE SET body = EXCLUDED.body, updated_at = EXCLUDED.updated_at`,
		d.Key, d.TaskID, strings.ReplaceAll(d.Author, "\x00", ""), strings.ReplaceAll(d.Body, "\x00", ""))
	return err
}

// deleteAskDraft deletes the draft of key, in the transaction recording
// its reply.
func deleteAskDraft(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, `DELETE FROM ask_drafts WHERE key = $1`, key)
	return err
}

// deleteFailedAskDraft deletes the draft of the dead-lettered action id
// when it is an ask or a chat, in the transaction that fails it: no reply
// will delete it. The draft's key is the reply's (asklane.ReplyKey:
// ask/<session>/<value>, the Session the last segment of the target
// kelos-session/<ns>/<name>; a chat on no task's
// global-chat/<value>/assistant).
func deleteFailedAskDraft(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM ask_drafts d USING actions a
		WHERE a.id = $1 AND a.kind IN ($2, $3)
			AND d.key IN ('ask/' || split_part(a.target, '/', 3) || '/' || a.value,
				'global-chat/' || a.value || '/assistant')`,
		id, string(action.AskSession), string(action.ChatSession))
	return err
}

// AskDrafts are the drafts of the task keyed task, by key (bytewise).
func (s *Store) AskDrafts(ctx context.Context, task int64) ([]AskDraft, error) {
	rows, err := s.pool.Query(ctx, `SELECT task_key, key, author, body, updated_at FROM ask_drafts
		WHERE task_key = $1 ORDER BY key COLLATE "C"`, task)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AskDraft, error) {
		var d AskDraft
		err := r.Scan(&d.TaskID, &d.Key, &d.Author, &d.Body, &d.At)
		return d, err
	})
}
