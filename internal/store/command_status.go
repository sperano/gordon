package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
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
// <reason>"); a create-task's or a cancel-build's action then writes
// NoteCreated once made, or NoteFailed, a space and why, once it is
// dead-lettered (finishAction).
// A batch of agent subtasks shares its command's row: each create notes
// it in turn, and a failure (the later creates cancelled behind it)
// leaves the row noted failed with the first failure's reason.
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
