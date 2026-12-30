package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// admissionLockKey is the advisory lock every submitter takes around its
// admission check and the create that follows ("gordon-a").
const admissionLockKey int64 = 0x676f72646f6e2d61

// admissionReleaseTimeout bounds the unlock and the close of the
// admission session, so a database that stopped answering cannot hold
// the caller.
const admissionReleaseTimeout = 5 * time.Second

// WithAdmission runs fn holding the database-wide admission lock, so the
// variant limit and branch checks of every worker replica, and the Task
// creates they admit, run one at a time. Waiting for the lock honours ctx.
//
// The lock is taken on a session of its own, outside the pool: a waiter
// holds no pool connection, so fn and the rest of the process keep the
// pool while submissions queue. The session is unlocked, then closed;
// closing it releases the lock in any case, so the result is fn's
// whatever the release does.
func (s *Store) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	return s.withSessionLock(ctx, "admission", "pg_advisory_lock($1)", "pg_advisory_unlock($1)", admissionLockKey, fn)
}

// withSessionLock runs fn holding the advisory lock lockCall($1) takes
// with arg, on a session of its own, outside the pool (WithAdmission's
// reasons), released by unlockCall($1), then the session's close. name
// prefixes the session's errors.
func (s *Store) withSessionLock(ctx context.Context, name, lockCall, unlockCall string, arg any,
	fn func(context.Context) error) error {
	conn, err := pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig.Copy())
	if err != nil {
		return fmt.Errorf("%s session: %w", name, err)
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), admissionReleaseTimeout)
		defer cancel()
		_, _ = conn.Exec(release, "SELECT "+unlockCall, arg) //nolint:errcheck // the close below releases it too
		_ = conn.Close(release)                              //nolint:errcheck // a failed close still ends the session
	}()
	if _, err := conn.Exec(ctx, "SELECT "+lockCall, arg); err != nil {
		return fmt.Errorf("%s lock: %w", name, err)
	}
	return fn(ctx)
}

// WithTargetLock runs fn holding the advisory lock on target (a
// notice's task), so two workers never both find a notice missing and
// both post it. Waiting for the lock honours ctx.
//
// The lock is taken on a session of its own, outside the pool, like
// WithAdmission's: fn reads and writes through the pool, so a lock held
// on a pool connection would make each holder need a second one, and
// as many holders as the pool has connections would wait on each other
// until their deadline. It is the same lock as targetLock's
// transaction-scoped one (WithTaskStatus, WithNoticeLock): the two kinds
// of one key exclude each other.
func (s *Store) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	return s.withSessionLock(ctx, "target", "pg_advisory_lock(hashtextextended($1, 0))",
		"pg_advisory_unlock(hashtextextended($1, 0))", targetLockKey(target), fn)
}

// WithTaskStatus runs fn holding target's lock (WithTargetLock's), with
// the status of the row of task taskID ("" when there
// is none) read on the lock's own transaction after the lock is taken:
// fn sees the latest committed status, and the read needs no second pool
// connection.
func (s *Store) WithTaskStatus(ctx context.Context, target string, taskID int64,
	fn func(context.Context, TaskStatus) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tasks WHERE id = $1`, taskID).Scan(&status)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("reading the task row: %w", err)
		}
		return fn(ctx, TaskStatus(status))
	})
}

// targetLock takes target's transaction-scoped advisory lock on tx.
func targetLock(ctx context.Context, tx pgx.Tx, target string) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", targetLockKey(target)); err != nil {
		return fmt.Errorf("target lock: %w", err)
	}
	return nil
}

// targetLockKey is the text whose hash keys target's advisory lock.
func targetLockKey(target string) string { return "gordon-target:" + target }

// conflictPassLock is the text whose hash keys the conflict
// reconciliation's advisory lock.
const conflictPassLock = "gordon/conflict-pass"

// WithConflictPass runs fn holding the conflict reconciliation's lock,
// on a session of its own (WithAdmission's reasons), so the passes of
// every worker replica run one at a time: each counts the conflict runs
// in flight before it queues more (GORDON_CONFLICT_MAX_RUNS), and two
// passes counting at once would both fill the same free room. Waiting
// for the lock honours ctx.
func (s *Store) WithConflictPass(ctx context.Context, fn func(context.Context) error) error {
	return s.withSessionLock(ctx, "conflict pass", "pg_advisory_lock(hashtextextended($1, 0))",
		"pg_advisory_unlock(hashtextextended($1, 0))", conflictPassLock, fn)
}
