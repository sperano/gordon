package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// NoticePost is Gordon's record of a notice's posts, by action key.
type NoticePost struct {
	// CommentID is the comment of the last confirmed post, 0 for none.
	CommentID int64
	// Attempted is when the earliest post since the last confirmed one
	// was attempted, zero when none is pending: such a post may have
	// been made without its comment id coming back.
	Attempted time.Time
	// Others are the comments recorded for the target's other notices,
	// read under the target lock only (WithNoticeLock): none of them is
	// this notice's post, whatever its text.
	Others []int64
}

func noticePost(ctx context.Context, q querier, key string) (NoticePost, error) {
	var p NoticePost
	var id *int64
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT comment_id, attempted_at FROM notice_posts WHERE key = $1`, key).Scan(&id, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return NoticePost{}, nil
	}
	if id != nil {
		p.CommentID = *id
	}
	if at != nil {
		p.Attempted = *at
	}
	return p, err
}

// NoticePost reads the record of the notice key (zero when none),
// without its target's other notices.
func (s *Store) NoticePost(ctx context.Context, key string) (NoticePost, error) {
	return noticePost(ctx, s.pool, key)
}

// NoticeAttempt records, before the notice key may be posted on target,
// that a post is attempted now, unless an earlier unconfirmed one is
// pending: recovery then looks for the post from the earliest. It
// commits on its own, so a post whose outcome is lost still leaves its
// attempt.
func (s *Store) NoticeAttempt(ctx context.Context, target, key string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO notice_posts (key, target, attempted_at) VALUES ($1, $2, now())
		ON CONFLICT (key) DO UPDATE SET attempted_at = coalesce(notice_posts.attempted_at, now()),
			updated_at = now()`, key, target)
	return err
}

// WithNoticeLock runs fn holding target's lock (WithTargetLock's), with
// the record of the notice key and its target's other notices' comments
// read on the lock's own transaction. The comment fn returns (> 0: the
// post it made, or the one it found) is recorded as the notice's
// confirmed post on that transaction, so the lock's connection serves
// every read and write.
func (s *Store) WithNoticeLock(ctx context.Context, target, key string,
	fn func(context.Context, NoticePost) (int64, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := targetLock(ctx, tx, target); err != nil {
			return err
		}
		p, err := noticePost(ctx, tx, key)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT comment_id FROM notice_posts
			WHERE target = $1 AND key <> $2 AND comment_id IS NOT NULL ORDER BY comment_id`, target, key)
		if err != nil {
			return err
		}
		if p.Others, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return err
		}
		id, err := fn(ctx, p)
		if err != nil || id <= 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO notice_posts (key, target, comment_id) VALUES ($1, $2, $3)
			ON CONFLICT (key) DO UPDATE SET comment_id = $3, attempted_at = NULL, updated_at = now()`, key, target, id)
		return err
	})
}
