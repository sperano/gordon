package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	noticeTarget = "vikunja/task/5"
	noticeKey    = "post-notice:vikunja/task/5:stop:run-a"
)

// recordComment confirms comment as key's post.
func recordComment(t *testing.T, s *store.Store, target, key string, comment int64) store.NoticePost {
	t.Helper()
	var seen store.NoticePost
	if err := s.WithNoticeLock(ctx, target, key, func(_ context.Context, p store.NoticePost) (int64, error) {
		seen = p
		return comment, nil
	}); err != nil {
		t.Fatalf("WithNoticeLock(%s): %v", key, err)
	}
	return seen
}

// TestNoticePostRecord: the earliest pending attempt is kept, a failed
// post keeps it, a confirmed post replaces it with the comment, and the
// lock reads the comments of the target's other notices only.
func TestNoticePostRecord(t *testing.T) {
	s, _ := storetest.Open(t)
	if p, err := s.NoticePost(ctx, noticeKey); err != nil || p.CommentID != 0 || !p.Attempted.IsZero() {
		t.Fatalf("no record = %+v, %v; want zero", p, err)
	}
	if err := s.NoticeAttempt(ctx, noticeTarget, noticeKey); err != nil {
		t.Fatal(err)
	}
	first, err := s.NoticePost(ctx, noticeKey)
	if err != nil || first.Attempted.IsZero() || first.CommentID != 0 {
		t.Fatalf("after an attempt = %+v, %v; want a pending attempt", first, err)
	}
	if err := s.NoticeAttempt(ctx, noticeTarget, noticeKey); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.NoticePost(ctx, noticeKey); !p.Attempted.Equal(first.Attempted) {
		t.Fatalf("second attempt at %v, want the first's %v kept", p.Attempted, first.Attempted)
	}
	boom := errors.New("lost answer")
	if err := s.WithNoticeLock(ctx, noticeTarget, noticeKey, func(context.Context, store.NoticePost) (int64, error) {
		return 0, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("failed post = %v, want its error", err)
	}
	if p, _ := s.NoticePost(ctx, noticeKey); !p.Attempted.Equal(first.Attempted) || p.CommentID != 0 {
		t.Fatalf("after a failed post = %+v, want the attempt kept", p)
	}
	recordComment(t, s, noticeTarget, "other-a", 3)
	recordComment(t, s, noticeTarget, "other-b", 2)
	recordComment(t, s, "vikunja/task/6", "elsewhere", 4)
	seen := recordComment(t, s, noticeTarget, noticeKey, 9)
	if !slices.Equal(seen.Others, []int64{2, 3}) || !seen.Attempted.Equal(first.Attempted) {
		t.Fatalf("under the lock = %+v, want the attempt and the target's other comments [2 3]", seen)
	}
	if p, _ := s.NoticePost(ctx, noticeKey); p.CommentID != 9 || !p.Attempted.IsZero() || p.Others != nil {
		t.Fatalf("after the post = %+v, want comment 9 and no attempt", p)
	}
	if err := s.NoticeAttempt(ctx, noticeTarget, noticeKey); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.NoticePost(ctx, noticeKey); p.CommentID != 9 || p.Attempted.IsZero() {
		t.Fatalf("a new attempt = %+v, want comment 9 kept and the attempt pending", p)
	}
}

// TestGrantWorkerRecordsNoticePosts: the worker records notice posts but
// cannot rewrite a record's key or target; the receiver cannot read them.
func TestGrantWorkerRecordsNoticePosts(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.NoticeAttempt(ctx, noticeTarget, noticeKey); err != nil {
		t.Fatalf("worker NoticeAttempt: %v", err)
	}
	recordComment(t, ws, noticeTarget, noticeKey, 9)
	if p, err := ws.NoticePost(ctx, noticeKey); err != nil || p.CommentID != 9 {
		t.Fatalf("worker NoticePost = %+v, %v; want comment 9", p, err)
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	for _, q := range []string{`UPDATE notice_posts SET key = 'x'`, `UPDATE notice_posts SET target = 'x'`,
		`DELETE FROM notice_posts`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	if _, err := rconn.Exec(ctx, `SELECT 1 FROM notice_posts`); !denied(err) {
		t.Errorf("receiver read = %v, want permission denied", err)
	}
}
