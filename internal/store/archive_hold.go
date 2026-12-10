package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// What keeps the Vikunja import from archiving a task: an archived task
// is read-only and, once Vikunja is off, nothing but the owner
// unarchives it, so a task still at work is left live.

// archiveBusyStatuses are the row statuses of a task at work: a start
// waiting, a run, a pull request in review or ready to merge.
var archiveBusyStatuses = []string{string(StatusQueued), string(StatusRunning), string(StatusReview),
	string(StatusReadyToMerge)}

// ErrNotArchived is an unarchive of a task that is not archived.
var ErrNotArchived = errors.New("task is not archived")

// archiveHold is why Vikunja task vikunjaID must not be archived: a run
// of it not finished, or its row queued, running, in review or ready
// to merge; "" when nothing holds it. It reads its row status before the
// import closes it.
func archiveHold(ctx context.Context, q querier, vikunjaID int64) (string, error) {
	var hold string
	err := q.QueryRow(ctx, `SELECT coalesce(
			(SELECT 'run ' || name || ' active' FROM runs
				WHERE identity->>'task_id' = $2 AND state <> $3 ORDER BY name LIMIT 1),
			(SELECT 'row ' || status FROM tasks WHERE vikunja_id = $1 AND status = ANY($4)),
			'')`, vikunjaID, strconv.FormatInt(vikunjaID, 10), runFinished, archiveBusyStatuses).Scan(&hold)
	return hold, err
}

// ownerUnarchived reports a task the owner unarchived.
func ownerUnarchived(ctx context.Context, q querier, vikunjaID int64) (bool, error) {
	var yes bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM vikunja_imports
		WHERE vikunja_id = $1 AND unarchived_at IS NOT NULL)`, vikunjaID).Scan(&yes)
	return yes, err
}

// UnarchiveTask makes Vikunja task vikunjaID's row live again, for good:
// the owner's way back from an archive (gordon import-vikunja
// --unarchive), recorded so a later import never archives it again.
// ErrNoTask without a row, ErrNotArchived for a task not archived.
func (s *Store) UnarchiveTask(ctx context.Context, vikunjaID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", taskSyncLock); err != nil {
			return fmt.Errorf("task sync lock: %w", err)
		}
		var archived bool
		err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM tasks WHERE vikunja_id = $1 FOR UPDATE`,
			vikunjaID).Scan(&archived)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoTask
		case err != nil:
			return err
		case !archived:
			return ErrNotArchived
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET archived_at = NULL, updated_at = now() WHERE vikunja_id = $1`,
			vikunjaID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE vikunja_imports SET unarchived_at = now() WHERE vikunja_id = $1`, vikunjaID)
		return err
	})
}

// archiveVerdict is whether the import archives t now, its row's
// archivedAt read under lock, and, when it does not, what holds it ("" for
// a task the owner unarchived, or one not to archive).
func archiveVerdict(ctx context.Context, q querier, t ImportedTask, archivedAt *time.Time) (bool, string, error) {
	switch {
	case !t.Archived:
		return false, "", nil
	case archivedAt != nil:
		return true, "", nil
	}
	if unarchived, err := ownerUnarchived(ctx, q, t.Row.VikunjaID); err != nil || unarchived {
		return false, "", err
	}
	if t.ArchiveHold != "" {
		return false, t.ArchiveHold, nil
	}
	hold, err := archiveHold(ctx, q, t.Row.VikunjaID)
	return hold == "", hold, err
}
