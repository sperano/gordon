package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
)

// Task attachments (migration v2 0013, 0028): the Vikunja import stores
// each attachment's metadata, and its content as chunks when it could
// read it (bounded memory: one chunk at a time), or why not; an upload
// is copied in whole (CopyUploads). The web role reads them back (the
// task page's list and GET /api/attachments/{id}), the worker too (the
// MCP server's attachment tools).

// AttachmentChunkBytes is the size of a stored content chunk.
const AttachmentChunkBytes = 1 << 20

// Why an attachment's content is not stored (task_attachments.missing).
const (
	// MissingTooLarge is content over the import's cap.
	MissingTooLarge = "too_large"
	// MissingGone is an attachment Vikunja listed but no longer serves.
	MissingGone = "not_found"
	// missingImporting marks the row while its chunks are written, in
	// the same transaction: no reader ever sees it.
	missingImporting = "importing"
)

// AttachmentMeta is what Vikunja says of an attachment.
type AttachmentMeta struct {
	VikunjaID int64
	// Task is the Vikunja id of its task, which must have a row.
	Task        int64
	FileName    string
	ContentType string
	Size        int64
	CreatedAt   time.Time
	Author      string
	SourcePath  string
}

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

// ErrAttachmentTask is an attachment whose task has no row.
var ErrAttachmentTask = errors.New("attachment's task has no row")

// ImportAttachment stores m's metadata and the content read from body,
// up to maxBytes: more is not stored (MissingTooLarge, its chunks rolled
// back). An attachment whose content is stored (its Vikunja id) is left
// as it is; one recorded without content takes the new metadata and
// content in the same transaction. A failure to read body fails the
// whole write: nothing changes, and a later import reads it again.
func (s *Store) ImportAttachment(ctx context.Context, m AttachmentMeta, body io.Reader, maxBytes int64) (StoredAttachment, error) {
	var out StoredAttachment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, claimed, err := claimAttachment(ctx, tx, m, missingImporting)
		if err != nil || !claimed {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM task_attachment_chunks WHERE attachment_id = $1`, id); err != nil {
			return err
		}
		n, sum, missing, err := writeChunks(ctx, tx, id, body, maxBytes)
		if err != nil {
			return err
		}
		if missing != "" {
			_, err = tx.Exec(ctx, `DELETE FROM task_attachment_chunks WHERE attachment_id = $1`, id)
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE task_attachments SET missing = $2 WHERE id = $1`, id, missing)
			}
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE task_attachments SET bytes = $2, sha256 = $3, missing = '' WHERE id = $1`,
			id, n, sum)
		return err
	})
	if err != nil {
		return out, err
	}
	return s.attachmentByVikunjaID(ctx, m.VikunjaID)
}

// RecordMissingAttachment stores m's metadata without content, missing
// saying why; an attachment whose content is stored is left as it is,
// one recorded without content takes the new reason.
func (s *Store) RecordMissingAttachment(ctx context.Context, m AttachmentMeta, missing string) error {
	if missing == "" || missing == missingImporting {
		return fmt.Errorf("attachment %d: %q is no reason", m.VikunjaID, missing)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, _, err := claimAttachment(ctx, tx, m, missing)
		return err
	})
}

// claimAttachment inserts m's row with missing, or sets an existing row
// of m's task recorded without content to m and missing (locking it),
// and returns its id and true; false when its content is stored (or it
// is another task's: the import reports that conflict).
func claimAttachment(ctx context.Context, tx pgx.Tx, m AttachmentMeta, missing string) (int64, bool, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO task_attachments
			(vikunja_id, task_id, file_name, content_type, size, created_at, author, source_path, missing)
		SELECT $1, t.id, $3, $4, $5, $6, $7, $8, $9 FROM tasks t WHERE t.task_key = $2
		ON CONFLICT (vikunja_id) DO NOTHING RETURNING id`,
		m.VikunjaID, m.Task, m.FileName, m.ContentType, m.Size, m.CreatedAt, m.Author, m.SourcePath, missing).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err == nil, err
	}
	err = tx.QueryRow(ctx, `UPDATE task_attachments a SET file_name = $3, content_type = $4, size = $5,
			created_at = $6, author = $7, source_path = $8, missing = $9, imported_at = now()
		FROM tasks t WHERE a.vikunja_id = $1 AND a.bytes IS NULL AND t.id = a.task_id AND t.task_key = $2
		RETURNING a.id`,
		m.VikunjaID, m.Task, m.FileName, m.ContentType, m.Size, m.CreatedAt, m.Author, m.SourcePath, missing).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err == nil, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM task_attachments WHERE vikunja_id = $1)`,
		m.VikunjaID).Scan(&exists); err != nil {
		return 0, false, err
	}
	if !exists {
		return 0, false, fmt.Errorf("attachment %d of task %d: %w", m.VikunjaID, m.Task, ErrAttachmentTask)
	}
	return 0, false, nil
}

// writeChunks copies body into id's chunks and returns its length and
// SHA-256, or MissingTooLarge past maxBytes.
func writeChunks(ctx context.Context, tx pgx.Tx, id int64, body io.Reader, maxBytes int64) (int64, []byte, string, error) {
	h := sha256.New()
	buf := make([]byte, AttachmentChunkBytes)
	var total int64
	for n := 0; ; n++ {
		k, err := io.ReadFull(body, buf)
		if k > 0 {
			if total += int64(k); total > maxBytes {
				return 0, nil, MissingTooLarge, nil
			}
			h.Write(buf[:k])
			if _, err := tx.Exec(ctx, `INSERT INTO task_attachment_chunks (attachment_id, n, data) VALUES ($1, $2, $3)`,
				id, n, buf[:k]); err != nil {
				return 0, nil, "", err
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return total, h.Sum(nil), "", nil
		}
		if err != nil {
			return 0, nil, "", err
		}
	}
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

func (s *Store) attachmentByVikunjaID(ctx context.Context, vikunjaID int64) (StoredAttachment, error) {
	return scanAttachment(s.pool.QueryRow(ctx, `SELECT `+attachmentColumns+` FROM task_attachments a
		WHERE a.vikunja_id = $1`, vikunjaID))
}

// AttachmentsOf reads the attachments of Vikunja task vikunjaID that
// mirror a Vikunja attachment, by Vikunja attachment id; the ones only
// Gordon holds are not Vikunja's.
func (s *Store) AttachmentsOf(ctx context.Context, vikunjaID int64) (map[int64]StoredAttachment, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+attachmentColumns+` FROM task_attachments a
		JOIN tasks t ON t.id = a.task_id WHERE t.task_key = $1 AND a.vikunja_id IS NOT NULL`, vikunjaID)
	if err != nil {
		return nil, err
	}
	out := map[int64]StoredAttachment{}
	err = forEach(rows, scanAttachment, func(a StoredAttachment) { out[a.VikunjaID] = a })
	return out, err
}

// StoredAttachmentIDs maps the Vikunja ids of the stored attachments
// (content kept) among vikunjaIDs to their Gordon ids.
func (s *Store) StoredAttachmentIDs(ctx context.Context, vikunjaIDs []int64) (map[int64]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT vikunja_id, id FROM task_attachments
		WHERE vikunja_id = ANY($1) AND bytes IS NOT NULL`, vikunjaIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]int64{}
	var v, id int64
	_, err = pgx.ForEachRow(rows, []any{&v, &id}, func() error {
		out[v] = id
		return nil
	})
	return out, err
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
