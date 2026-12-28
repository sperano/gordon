package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Attachment copies (migration v2 202612280616_attachment_copies.sql):
// an agent's new task takes copies of attachments of tasks it reads
// (create_task's copy_attachments), content included, made by the
// worker once the task is created. A copy names its source
// (task_attachments.copied_from), once per task.

// ErrCopyTask is an attachment copied into a task that has no row.
var ErrCopyTask = errors.New("copy's task has no row")

// AttachmentOwner reads attachment id and the Gordon task (its id) it is
// attached to; ErrNoAttachment for an id with no attachment.
func (s *Store) AttachmentOwner(ctx context.Context, id int64) (int64, StoredAttachment, error) {
	var task int64
	a, err := scanAttachmentOf(s.pool.QueryRow(ctx, `SELECT a.task_id, `+attachmentColumns+` FROM task_attachments a
		WHERE a.id = $1`, id), &task)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, a, fmt.Errorf("attachment %d: %w", id, ErrNoAttachment)
	}
	return task, a, err
}

// CopyAttachments copies each of attachments, in order, into the
// attachments of Gordon task task (its row must exist: ErrCopyTask),
// content included, in one transaction, and returns the copies as
// stored. One copied into task already is left as it is and returned
// too; an unknown one, or one without stored content, is refused
// (ErrNoAttachment): nothing is copied then.
func (s *Store) CopyAttachments(ctx context.Context, task int64, attachments []int64) ([]StoredAttachment, error) {
	out := make([]StoredAttachment, 0, len(attachments))
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE id = $1 FOR SHARE`, task).Scan(&one)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("task %d: %w", task, ErrCopyTask)
		case err != nil:
			return err
		}
		for _, id := range attachments {
			a, err := copyAttachment(ctx, tx, task, id)
			if err != nil {
				return err
			}
			out = append(out, a)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// copyAttachment copies attachment id into task's attachments unless it
// is copied already, and returns its copy.
func copyAttachment(ctx context.Context, tx pgx.Tx, task, id int64) (StoredAttachment, error) {
	var copied int64
	err := tx.QueryRow(ctx, `INSERT INTO task_attachments
			(copied_from, task_id, file_name, content_type, size, created_at, author, bytes, sha256)
		SELECT a.id, $2, a.file_name, a.content_type, a.size, now(), a.author, a.bytes, a.sha256
		FROM task_attachments a WHERE a.id = $1 AND a.bytes IS NOT NULL
		ON CONFLICT (task_id, copied_from) DO NOTHING RETURNING id`, id, task).Scan(&copied)
	switch {
	case err == nil:
		_, err = tx.Exec(ctx, `INSERT INTO task_attachment_chunks (attachment_id, n, data)
			SELECT $1, n, data FROM task_attachment_chunks WHERE attachment_id = $2`, copied, id)
		if err != nil {
			return StoredAttachment{}, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return StoredAttachment{}, err
	}
	a, err := scanAttachment(tx.QueryRow(ctx, `SELECT `+attachmentColumns+` FROM task_attachments a
		WHERE a.task_id = $1 AND a.copied_from = $2`, task, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, fmt.Errorf("attachment %d: %w", id, ErrNoAttachment)
	}
	return a, err
}

// AttachmentsCopied reports every one of attachments copied into the
// attachments of Gordon task task.
func (s *Store) AttachmentsCopied(ctx context.Context, task int64, attachments []int64) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM task_attachments WHERE task_id = $1 AND copied_from = ANY($2)`,
		task, attachments).Scan(&n)
	return err == nil && n == len(attachments), err
}
