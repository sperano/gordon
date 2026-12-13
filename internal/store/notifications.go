package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Notification is one of the owner's notifications (v2 migration 0046):
// task entered Kind (StatusWaitingOnYou or StatusReadyToMerge) at At.
// ReadAt is nil while it is unread: Notifications lists only those.
type Notification struct {
	ID      int64
	Task    int64
	Title   string
	Project string
	Kind    TaskStatus
	At      time.Time
	ReadAt  *time.Time
}

// notificationsRead reads the latest $1 unread notifications, newest
// first, with their task's title and project: a read one is no longer
// listed, and a deleted task's are left out, as the inbox leaves the
// task out.
const notificationsRead = `SELECT n.id, n.task_id, t.title, t.project, n.kind, n.at, n.read_at
	FROM notifications n JOIN tasks t ON t.id = n.task_id
	WHERE n.read_at IS NULL AND t.deleted_at IS NULL
	ORDER BY n.id DESC LIMIT $1`

// notificationsUnread counts the unread notifications of the tasks not
// deleted.
const notificationsUnread = `SELECT count(*) FROM notifications n JOIN tasks t ON t.id = n.task_id
	WHERE n.read_at IS NULL AND t.deleted_at IS NULL`

// Notifications reads the latest limit unread notifications, newest
// first, and how many are unread in all (also those past limit), leaving
// out a deleted task's. A notification marked read is not listed again.
func (s *Store) Notifications(ctx context.Context, limit int) ([]Notification, int, error) {
	rows, err := s.pool.Query(ctx, notificationsRead, limit)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notification, error) {
		var n Notification
		err := r.Scan(&n.ID, &n.Task, &n.Title, &n.Project, &n.Kind, &n.At, &n.ReadAt)
		return n, err
	})
	if err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.pool.QueryRow(ctx, notificationsUnread).Scan(&unread)
	return out, unread, err
}

// MarkNotificationsRead marks read the unread notifications up to id
// upTo, only task's (a Gordon id) when task is not nil, and answers how
// many it marked. An id past upTo stays unread: one the reader has not
// seen yet.
func (s *Store) MarkNotificationsRead(ctx context.Context, upTo int64, task *int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE notifications SET read_at = now()
		WHERE read_at IS NULL AND id <= $1 AND ($2::bigint IS NULL OR task_id = $2)`, upTo, task)
	return tag.RowsAffected(), err
}
