package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
)

// Inbox row states, as CommandStatus reports them.
const (
	InboxPending = "pending"
	InboxDone    = "done"
	InboxFailed  = "failed"
)

// A command row's outcome note: its last_error once it is done, which the
// web app reads (CommandStatus) where no transcript entry says what
// became of the command. The decision writes the verdict of a command
// that did nothing (Transcript.Verdict: "refused <reason>", "unchanged
// <reason>"); a create-task's action then writes NoteCreated, or
// NoteFailed, a space and why, once it is dead-lettered.
const (
	NoteCreated = "created"
	NoteFailed  = "failed"
)

// CommandStatus is how far the inbox row stored under a command's
// delivery key got: its state (InboxPending, InboxDone or InboxFailed)
// and its note (its last_error: a dead-letter's reason, or a done row's
// outcome note).
type CommandStatus struct {
	State string
	Note  string
}

// CommandStatus reads the inbox row stored under deliveryKey; ok is false
// when there is none.
func (s *Store) CommandStatus(ctx context.Context, deliveryKey string) (st CommandStatus, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT state, last_error FROM inbox WHERE delivery_key = $1`,
		deliveryKey).Scan(&st.State, &st.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommandStatus{}, false, nil
	}
	return st, err == nil, err
}

// finishNoted runs finish, an UPDATE of the leased action that returns
// its inbox_id and kind, and, for a create-task, writes note on its
// command's inbox row in the same statement; ErrLeaseLost when the
// action was not updated.
func finishNoted(ctx context.Context, q querier, finish, note string, args ...any) error {
	n := len(args) + 1
	var updated int
	err := q.QueryRow(ctx, `WITH a AS (`+finish+`),
		noted AS (UPDATE inbox i SET last_error = $`+strconv.Itoa(n)+` FROM a
			WHERE i.id = a.inbox_id AND a.kind = '`+string(action.CreateTask)+`')
		SELECT count(*) FROM a`, append(args, note)...).Scan(&updated)
	if err != nil {
		return err
	}
	if updated == 0 {
		return ErrLeaseLost
	}
	return nil
}
