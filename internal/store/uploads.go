package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Uploads (migration v2 0020, 0028): a file the owner attaches to a task
// in the web app is stored as it is picked (StoreUpload, the web role),
// before a new task exists, then copied into the task's attachments
// (CopyUploads): by the worker for a task it creates, by the web role for
// an existing one. An agent's image (the MCP server's attach_image) is
// stored and copied into its own task's attachments at once
// (StoreTaskUpload, the worker).

// MaxUploadBytes bounds one upload's content: a screenshot, not an
// archive. The whole content is held in memory while it is stored.
const MaxUploadBytes = 10 << 20

// MaxUploadNameBytes bounds an upload's file name (the column's check).
const MaxUploadNameBytes = 255

// Upload is a stored upload's metadata.
type Upload struct {
	ID          int64
	FileName    string
	ContentType string
	Bytes       int64
	CreatedAt   time.Time
	// Author is who stored it: the web mode's owner.
	Author string
}

// Refusals of an upload.
var (
	// ErrNoUpload is an upload id with no stored upload.
	ErrNoUpload = errors.New("no such upload")
	// ErrBadUpload is an upload with no content, too much, or a file
	// name that is empty or too long.
	ErrBadUpload = errors.New("bad upload")
	// ErrUploadTask is an upload copied into the attachments of a task
	// that has no row.
	ErrUploadTask = errors.New("upload's task has no row")
	// ErrUploadElsewhere is an upload copied into another task's
	// attachments already: an upload is one task's.
	ErrUploadElsewhere = errors.New("upload attached to another task")
	// ErrUploadArchived is an upload copied into the attachments of an
	// archived task by CopyUploadsUnarchived.
	ErrUploadArchived = errors.New("upload's task is archived")
)

// StoreUpload stores content under name and contentType, by author, in
// AttachmentChunkBytes chunks, in one transaction.
func (s *Store) StoreUpload(ctx context.Context, name, contentType, author string, content []byte) (Upload, error) {
	if err := checkUpload(name, content); err != nil {
		return Upload{}, err
	}
	var u Upload
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		u, err = insertUpload(ctx, tx, name, contentType, author, content)
		return err
	})
	return u, err
}

// StoreTaskUpload stores content as StoreUpload does and copies it into
// the attachments of Gordon task task, in one transaction: an agent's
// image, attached to its own task as it is stored. A task with no row is
// refused (ErrUploadTask), as is an archived one (ErrUploadArchived):
// nothing is stored then.
func (s *Store) StoreTaskUpload(ctx context.Context, task int64, name, contentType, author string,
	content []byte) (Upload, StoredAttachment, error) {
	if err := checkUpload(name, content); err != nil {
		return Upload{}, StoredAttachment{}, err
	}
	var u Upload
	var a StoredAttachment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTaskForCopy(ctx, tx, task, true); err != nil {
			return err
		}
		var err error
		if u, err = insertUpload(ctx, tx, name, contentType, author, content); err != nil {
			return err
		}
		a, err = copyUpload(ctx, tx, task, u.ID)
		return err
	})
	if err != nil {
		return Upload{}, StoredAttachment{}, err
	}
	return u, a, nil
}

// checkUpload refuses an upload with an empty or too long name, or with
// no content or too much (ErrBadUpload).
func checkUpload(name string, content []byte) error {
	switch {
	case name == "" || len(name) > MaxUploadNameBytes:
		return fmt.Errorf("%w: file name must be 1 to %d bytes", ErrBadUpload, MaxUploadNameBytes)
	case len(content) == 0 || len(content) > MaxUploadBytes:
		return fmt.Errorf("%w: content must be 1 to %d bytes", ErrBadUpload, MaxUploadBytes)
	}
	return nil
}

// insertUpload inserts one upload and its chunks in tx.
func insertUpload(ctx context.Context, tx pgx.Tx, name, contentType, author string, content []byte) (Upload, error) {
	sum := sha256.Sum256(content)
	var u Upload
	err := tx.QueryRow(ctx, `INSERT INTO uploads (file_name, content_type, bytes, sha256, author)
		VALUES ($1, $2, $3, $4, $5) RETURNING id, file_name, content_type, bytes, created_at, author`,
		name, contentType, len(content), sum[:], author).Scan(&u.ID, &u.FileName, &u.ContentType, &u.Bytes,
		&u.CreatedAt, &u.Author)
	if err != nil {
		return u, err
	}
	for n := 0; n*AttachmentChunkBytes < len(content); n++ {
		chunk := content[n*AttachmentChunkBytes : min((n+1)*AttachmentChunkBytes, len(content))]
		if _, err := tx.Exec(ctx, `INSERT INTO upload_chunks (upload_id, n, data) VALUES ($1, $2, $3)`,
			u.ID, n, chunk); err != nil {
			return u, err
		}
	}
	return u, nil
}

// MissingUploads are the ids among ids with no stored upload, in ids'
// order.
func (s *Store) MissingUploads(ctx context.Context, ids []int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT i FROM unnest($1::bigint[]) WITH ORDINALITY AS x (i, o)
		WHERE NOT EXISTS (SELECT 1 FROM uploads u WHERE u.id = x.i) ORDER BY o`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// UploadContent reads upload id's metadata and whole content;
// ErrNoUpload for an id with no stored upload.
func (s *Store) UploadContent(ctx context.Context, id int64) (Upload, []byte, error) {
	var u Upload
	err := s.pool.QueryRow(ctx, `SELECT id, file_name, content_type, bytes, created_at, author FROM uploads WHERE id = $1`,
		id).Scan(&u.ID, &u.FileName, &u.ContentType, &u.Bytes, &u.CreatedAt, &u.Author)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, nil, fmt.Errorf("upload %d: %w", id, ErrNoUpload)
	}
	if err != nil {
		return u, nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT data FROM upload_chunks WHERE upload_id = $1 ORDER BY n`, id)
	if err != nil {
		return u, nil, err
	}
	var buf bytes.Buffer
	var chunk []byte
	if _, err := pgx.ForEachRow(rows, []any{&chunk}, func() error {
		buf.Write(chunk)
		return nil
	}); err != nil {
		return u, nil, err
	}
	if int64(buf.Len()) != u.Bytes {
		return u, nil, fmt.Errorf("upload %d: %d bytes stored of %d", id, buf.Len(), u.Bytes)
	}
	return u, buf.Bytes(), nil
}

// CopyUploads copies each of uploads, in order, into the attachments of
// Gordon task task (its row must exist: ErrUploadTask), content
// included, in one transaction, and returns them as stored. An upload
// copied into task already is left as it is and returned too; one
// copied into another task is refused (ErrUploadElsewhere), as is an
// unknown one (ErrNoUpload): nothing is copied then.
func (s *Store) CopyUploads(ctx context.Context, task int64, uploads []int64) ([]StoredAttachment, error) {
	return s.copyUploads(ctx, task, uploads, false)
}

// CopyUploadsUnarchived is CopyUploads that also refuses a task that is
// archived (ErrUploadArchived), checked under a lock on the task's row,
// so an archive waits for the copy and the copy for the archive.
func (s *Store) CopyUploadsUnarchived(ctx context.Context, task int64, uploads []int64) ([]StoredAttachment, error) {
	return s.copyUploads(ctx, task, uploads, true)
}

// copyUploads is CopyUploads, refusing an archived task when
// refuseArchived.
func (s *Store) copyUploads(ctx context.Context, task int64, uploads []int64, refuseArchived bool) ([]StoredAttachment, error) {
	out := make([]StoredAttachment, 0, len(uploads))
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTaskForCopy(ctx, tx, task, refuseArchived); err != nil {
			return err
		}
		for _, id := range uploads {
			a, err := copyUpload(ctx, tx, task, id)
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

// lockTaskForCopy locks Gordon task task's row against an archive
// (FOR SHARE) for a copy into its attachments: ErrUploadTask without a
// row, ErrUploadArchived for an archived one when refuseArchived.
func lockTaskForCopy(ctx context.Context, tx pgx.Tx, task int64, refuseArchived bool) error {
	var archived bool
	err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM tasks WHERE id = $1 FOR SHARE`, task).Scan(&archived)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("task %d: %w", task, ErrUploadTask)
	case err != nil:
		return err
	case archived && refuseArchived:
		return fmt.Errorf("task %d: %w", task, ErrUploadArchived)
	}
	return nil
}

// copyUpload copies upload id into task's attachments unless it is
// copied already, and returns its attachment.
func copyUpload(ctx context.Context, tx pgx.Tx, task, id int64) (StoredAttachment, error) {
	var att int64
	err := tx.QueryRow(ctx, `INSERT INTO task_attachments
			(upload_id, task_id, file_name, content_type, size, created_at, author, bytes, sha256)
		SELECT u.id, $2, u.file_name, u.content_type, u.bytes, now(), u.author, u.bytes, u.sha256
		FROM uploads u WHERE u.id = $1
		ON CONFLICT (upload_id) DO NOTHING RETURNING id`, id, task).Scan(&att)
	switch {
	case err == nil:
		_, err = tx.Exec(ctx, `INSERT INTO task_attachment_chunks (attachment_id, n, data)
			SELECT $1, n, data FROM upload_chunks WHERE upload_id = $2`, att, id)
		if err != nil {
			return StoredAttachment{}, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return StoredAttachment{}, err
	}
	var owner int64
	a, err := scanAttachmentOf(tx.QueryRow(ctx, `SELECT a.task_id, `+attachmentColumns+` FROM task_attachments a
		WHERE a.upload_id = $1`, id), &owner)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return a, fmt.Errorf("upload %d: %w", id, ErrNoUpload)
	case err != nil:
		return a, err
	case owner != task:
		return a, fmt.Errorf("upload %d: %w %d", id, ErrUploadElsewhere, owner)
	}
	return a, nil
}

// UploadsCopied reports every one of uploads copied into the
// attachments of Gordon task task.
func (s *Store) UploadsCopied(ctx context.Context, task int64, uploads []int64) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM task_attachments WHERE task_id = $1 AND upload_id = ANY($2)`,
		task, uploads).Scan(&n)
	return err == nil && n == len(uploads), err
}
