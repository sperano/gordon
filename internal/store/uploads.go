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

// Uploads (migration v2 0020): a file the owner attaches to a new task
// in the web app is stored as it is picked, before its task exists
// (StoreUpload, the web role); the worker reads it back (UploadContent),
// attaches it to the task it creates in Vikunja, then copies it into the
// task's attachments (AttachUpload).

// MaxUploadBytes bounds one upload's content: a screenshot, not an
// archive. The whole content is held in memory while it is stored and
// while the worker attaches it.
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
}

// Refusals of an upload.
var (
	// ErrNoUpload is an upload id with no stored upload.
	ErrNoUpload = errors.New("no such upload")
	// ErrBadUpload is an upload with no content, too much, or a file
	// name that is empty or too long.
	ErrBadUpload = errors.New("bad upload")
	// ErrUploadTask is an upload copied into the attachments of a task
	// that has no row yet.
	ErrUploadTask = errors.New("upload's task has no row")
)

// StoreUpload stores content under name and contentType, in
// AttachmentChunkBytes chunks, in one transaction.
func (s *Store) StoreUpload(ctx context.Context, name, contentType string, content []byte) (Upload, error) {
	switch {
	case name == "" || len(name) > MaxUploadNameBytes:
		return Upload{}, fmt.Errorf("%w: file name must be 1 to %d bytes", ErrBadUpload, MaxUploadNameBytes)
	case len(content) == 0 || len(content) > MaxUploadBytes:
		return Upload{}, fmt.Errorf("%w: content must be 1 to %d bytes", ErrBadUpload, MaxUploadBytes)
	}
	sum := sha256.Sum256(content)
	var u Upload
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO uploads (file_name, content_type, bytes, sha256)
			VALUES ($1, $2, $3, $4) RETURNING id, file_name, content_type, bytes, created_at`,
			name, contentType, len(content), sum[:]).Scan(&u.ID, &u.FileName, &u.ContentType, &u.Bytes, &u.CreatedAt)
		if err != nil {
			return err
		}
		for n := 0; n*AttachmentChunkBytes < len(content); n++ {
			chunk := content[n*AttachmentChunkBytes : min((n+1)*AttachmentChunkBytes, len(content))]
			if _, err := tx.Exec(ctx, `INSERT INTO upload_chunks (upload_id, n, data) VALUES ($1, $2, $3)`,
				u.ID, n, chunk); err != nil {
				return err
			}
		}
		return nil
	})
	return u, err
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
	err := s.pool.QueryRow(ctx, `SELECT id, file_name, content_type, bytes, created_at FROM uploads WHERE id = $1`,
		id).Scan(&u.ID, &u.FileName, &u.ContentType, &u.Bytes, &u.CreatedAt)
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

// UploadAttachment names an upload attached to a Vikunja task: the
// attachment Vikunja made of it.
type UploadAttachment struct {
	Upload int64
	// Task and Attachment are the Vikunja ids of the task and of the
	// attachment; FileName is the attachment's.
	Task       int64
	Attachment int64
	FileName   string
	CreatedAt  time.Time
	Author     string
}

// AttachUpload copies upload a.Upload into the attachments of task
// a.Task (its row must exist: ErrUploadTask) as attachment a.Attachment,
// content included, in one transaction; an attachment already stored
// under a.Attachment is left as it is.
func (s *Store) AttachUpload(ctx context.Context, a UploadAttachment) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO task_attachments
				(vikunja_id, task_id, file_name, content_type, size, created_at, author, source_path, bytes, sha256)
			SELECT $3, t.id, $4, u.content_type, u.bytes, $5, $6, $7, u.bytes, u.sha256
			FROM uploads u, tasks t WHERE u.id = $1 AND t.vikunja_id = $2
			ON CONFLICT (vikunja_id) DO NOTHING RETURNING id`,
			a.Upload, a.Task, a.Attachment, a.FileName, a.CreatedAt, a.Author,
			fmt.Sprintf("/tasks/%d/attachments/%d", a.Task, a.Attachment)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return attachUploadMissing(ctx, tx, a)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO task_attachment_chunks (attachment_id, n, data)
			SELECT $1, n, data FROM upload_chunks WHERE upload_id = $2`, id, a.Upload)
		return err
	})
}

// attachUploadMissing is why AttachUpload inserted nothing: nil for an
// attachment stored already, else the missing upload or task row.
func attachUploadMissing(ctx context.Context, tx pgx.Tx, a UploadAttachment) error {
	var stored, upload, task bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_attachments WHERE vikunja_id = $1),
			EXISTS (SELECT 1 FROM uploads WHERE id = $2), EXISTS (SELECT 1 FROM tasks WHERE vikunja_id = $3)`,
		a.Attachment, a.Upload, a.Task).Scan(&stored, &upload, &task)
	switch {
	case err != nil:
		return err
	case stored:
		return nil
	case !upload:
		return fmt.Errorf("upload %d: %w", a.Upload, ErrNoUpload)
	case !task:
		return fmt.Errorf("upload %d to task %d: %w", a.Upload, a.Task, ErrUploadTask)
	}
	return fmt.Errorf("upload %d to task %d: nothing inserted", a.Upload, a.Task)
}
