package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
)

// askAnswerFunction is the SQL function notifying the owner of an
// answer (v2 202612270546_ask_answer_notification), the one the worker
// role may execute.
const askAnswerFunction = "ask_answer_notification(bigint)"

// AskAnswer is what recording an ask's reply does to its task
// (asklane.Answered): Change, when not nil, the status change it makes,
// whose move into waiting_on_you notifies the owner (the status
// trigger); when the status stays (Change nil or not applying), a
// waiting_on_you notification all the same while the task's status is
// one of Notify, so the owner hears of every answer.
type AskAnswer struct {
	Change *route.StatusChange
	Notify []TaskStatus
}

// RecordAskReply appends an ask-lane reply to its task's transcript, at
// the time of the write, under the task's transcript lock (migration v2
// 0004). An entry whose key is recorded already adds nothing, so a reply
// recorded before a lost answer is never recorded twice. then, when not
// nil, is what the reply does to its task (AskAnswer), written in the
// same transaction and only with the entry: a reply recorded already
// changes no status and notifies no answer again, nor does one while
// another ask on the task is unanswered (askUnansweredSQL: a fan-out's
// second Session still at work). The task row is locked before the
// transcript lock, the order every writer takes them in, so of two
// replies recorded at once the later sees the earlier. The reply's
// draft (ask_drafts) goes in the same transaction, and its delivery
// (ask_deliveries) is marked answered there: the ask's token dies.
func (s *Store) RecordAskReply(ctx context.Context, e TranscriptEntry, then *AskAnswer) error {
	e = withoutNUL(e)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if then != nil {
			if err := lockTaskRow(ctx, tx, e.TaskID); err != nil {
				return err
			}
		}
		added, err := addKeyedEntry(ctx, tx, e)
		if err == nil {
			err = deleteAskDraft(ctx, tx, e.Key)
		}
		if err == nil {
			err = answerAskDelivery(ctx, tx, e.Key)
		}
		if err != nil || !added || then == nil {
			return err
		}
		return answerUnlessAsked(ctx, tx, e.TaskID, *then)
	})
}

// answerUnlessAsked does a to task unless another ask on it is under
// way and unanswered (askUnansweredSQL). The caller holds the task row
// lock.
func answerUnlessAsked(ctx context.Context, tx pgx.Tx, task int64, a AskAnswer) error {
	var pending bool
	if err := tx.QueryRow(ctx, askUnansweredSQL, strconv.FormatInt(task, 10)).Scan(&pending); err != nil || pending {
		return err
	}
	changed, err := changeStatus(ctx, tx, route.Decision{StatusChange: a.Change})
	if err != nil || changed || len(a.Notify) == 0 {
		return err
	}
	return notifyAnswer(ctx, tx, task, a.Notify)
}

// notifyAnswer notifies the owner of an answer on task (askAnswerFunction)
// when its row is in one of statuses; a chat task, or one deleted,
// notifies nothing.
func notifyAnswer(ctx context.Context, tx pgx.Tx, task int64, statuses []TaskStatus) error {
	names := make([]string, len(statuses))
	for i, s := range statuses {
		names[i] = string(s)
	}
	_, err := tx.Exec(ctx, `SELECT ask_answer_notification(id) FROM tasks
		WHERE id = $1 AND status = ANY($2) AND deleted_at IS NULL AND `+notChat, task, names)
	if err != nil {
		return fmt.Errorf("notify task %d of an answer: %w", task, err)
	}
	return nil
}

// settleFailedAsk makes the ask task (ModeAsk) of a dead-lettered
// ask-session action u wait on the owner, from running, once no other
// ask on it is under way and unanswered: the failed ask was the last
// thing keeping it running, and no reply will move it. The task row is
// locked first, as RecordAskReply locks it, so of a reply and a failure
// recorded at once the later sees the earlier. Any other action, a task
// in another mode or without a row, is left alone. A planning request's
// ask fails its request first (settleFailedPlanning).
func settleFailedAsk(ctx context.Context, tx pgx.Tx, u unmade) error {
	if action.Kind(u.Kind) != action.AskSession {
		return nil
	}
	if err := settleFailedPlanning(ctx, tx, u); err != nil {
		return err
	}
	key, _, _ := strings.Cut(u.Value, "/")
	task, err := strconv.ParseInt(key, 10, 64)
	if err != nil {
		return nil
	}
	if err := lockTaskRow(ctx, tx, task); err != nil {
		return err
	}
	var askTask bool
	err = tx.QueryRow(ctx, `SELECT mode = $2 FROM tasks WHERE id = $1`, task, string(ModeAsk)).Scan(&askTask)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil || !askTask:
		return err
	}
	return answerUnlessAsked(ctx, tx, task, AskAnswer{Change: &route.StatusChange{TaskID: task,
		Status: route.StatusWaitingOnYou, From: []string{route.StatusRunning}}})
}

// askUnansweredSQL reports whether an ask on task $1 is unfinished and
// its reply not recorded: an ask-session action pending, running or
// ambiguous whose reply key (asklane.ReplyKey: ask/<session>/<value>,
// the Session the last segment of the target kelos-session/<ns>/<name>)
// has no transcript entry. A failed ask is no longer under way.
var askUnansweredSQL = `SELECT EXISTS (
	SELECT 1 FROM actions a
	WHERE a.kind = '` + string(action.AskSession) + `'
		AND a.state IN ('` + ActionPending + `', '` + ActionRunning + `', '` + ActionAmbiguous + `')
		AND CASE WHEN a.kind = '` + string(action.AskSession) + `' THEN a.detail::jsonb->>'task' END = $1
		AND NOT EXISTS (SELECT 1 FROM transcript_entries t
			WHERE t.key = 'ask/' || split_part(a.target, '/', 3) || '/' || a.value))`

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
	tag, err := tx.Exec(ctx, `INSERT INTO transcript_entries (task_key, source, kind, author, detail, ref, body, key)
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
