package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Task attachments (migration v2 0013, 0028): the retired Vikunja import
// stored each attachment's metadata, and its content as chunks when it
// could read it, or why not; an upload is copied in whole (CopyUploads). The web role reads them back (the
// task page's list and GET /api/attachments/{id}), the worker too (the
// MCP server's attachment tools).

// AttachmentChunkBytes is the size of a stored content chunk.
const AttachmentChunkBytes = 1 << 20

// Why an attachment's content is not stored (task_attachments.missing).
const (
	// MissingTooLarge is content the retired Vikunja import found over
	// its cap.
	MissingTooLarge = "too_large"
	// MissingGone is an attachment Vikunja listed but no longer served
	// to the retired import.
	MissingGone = "not_found"
)

// NoUploadID is the UploadID of an attachment not copied from an upload.
const NoUploadID int64 = 0

// StoredAttachment is an attachment as Gordon holds it: imported from
// Vikunja, or copied from an upload.
type StoredAttachment struct {
	ID int64
	// VikunjaID is the Vikunja attachment it mirrors, NoVikunjaID for one
	// only Gordon holds (an upload).
	VikunjaID int64
	// UploadID is the upload it was copied from, NoUploadID for one the
	// import copied from Vikunja.
	UploadID    int64
	FileName    string
	ContentType string
	Size        int64
	CreatedAt   time.Time
	Author      string
	// Bytes is the stored content's length and Missing "", or Missing
	// says why it is not stored.
	Bytes   int64
	Missing string
}

// attachmentColumns are a StoredAttachment's columns of a, in
// scanAttachment's order.
const attachmentColumns = `a.id, coalesce(a.vikunja_id, 0), coalesce(a.upload_id, 0), a.file_name, a.content_type, a.size, a.created_at, a.author,
	coalesce(a.bytes, 0), a.missing`

func scanAttachment(row pgx.Row) (StoredAttachment, error) {
	return scanAttachmentOf(row)
}

// scanAttachmentOf scans the columns before attachmentColumns into
// first, then a StoredAttachment.
func scanAttachmentOf(row pgx.Row, first ...any) (StoredAttachment, error) {
	var a StoredAttachment
	err := row.Scan(append(first, &a.ID, &a.VikunjaID, &a.UploadID, &a.FileName, &a.ContentType, &a.Size, &a.CreatedAt, &a.Author,
		&a.Bytes, &a.Missing)...)
	return a, err
}

// TaskAttachments reads the attachments of Gordon task id, oldest first.
func (s *Store) TaskAttachments(ctx context.Context, id int64) ([]StoredAttachment, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+attachmentColumns+` FROM task_attachments a
		WHERE a.task_id = $1 ORDER BY a.created_at, a.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoredAttachment, error) { return scanAttachment(r) })
}

// ErrNoAttachment is an attachment id with no stored content.
var ErrNoAttachment = errors.New("no such attachment")

// AttachmentContent reads attachment id's metadata and hands it to start,
// then its content to write chunk by chunk, in order (memory: one
// chunk); ErrNoAttachment, before start is called, for an id without
// stored content.
func (s *Store) AttachmentContent(ctx context.Context, id int64,
	start func(StoredAttachment) error, write func(chunk []byte) error) error {
	a, err := scanAttachment(s.pool.QueryRow(ctx, `SELECT `+attachmentColumns+` FROM task_attachments a
		WHERE a.id = $1 AND a.bytes IS NOT NULL`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoAttachment
	}
	if err != nil {
		return err
	}
	if err := start(a); err != nil {
		return err
	}
	rows, err := s.pool.Query(ctx, `SELECT data FROM task_attachment_chunks WHERE attachment_id = $1 ORDER BY n`, id)
	if err != nil {
		return err
	}
	var chunk []byte
	_, err = pgx.ForEachRow(rows, []any{&chunk}, func() error { return write(chunk) })
	return err
}

// forEach scans each row with scan and hands it to fn.
func forEach[T any](rows pgx.Rows, scan func(pgx.Row) (T, error), fn func(T)) error {
	defer rows.Close()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return err
		}
		fn(v)
	}
	return rows.Err()
}
