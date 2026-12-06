// Package lifecycletest has an in-memory lifecycle.NoticeLog for the
// executors' tests, keeping its records as the store does.
package lifecycletest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// NoticeLog is an in-memory notice record (the store's notice_posts).
type NoticeLog struct {
	mu sync.Mutex
	// Now is the time an attempt is recorded at.
	Now time.Time
	// Posts are the records by action key.
	Posts map[string]store.NoticePost
	// Targets are the targets locked, in order.
	Targets []string
	// OnLock runs once the lock is taken, before the record is read (a
	// twin another worker posted meanwhile).
	OnLock func(target string)
	// ReadErr fails NoticePost; AttemptErr fails NoticeAttempt.
	ReadErr, AttemptErr error
	// Deadline and Bounded are the last lock's context deadline.
	Deadline time.Time
	Bounded  bool
	held     bool
	targets  map[string]string // by key
}

// New is an empty log recording attempts at now.
func New(now time.Time) *NoticeLog {
	return &NoticeLog{Now: now, Posts: map[string]store.NoticePost{}, targets: map[string]string{}}
}

// Held reports whether a lock's fn is running.
func (l *NoticeLog) Held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held
}

// Post is the record of key.
func (l *NoticeLog) Post(key string) store.NoticePost {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Posts[key]
}

// NoticePost reads the record of key.
func (l *NoticeLog) NoticePost(_ context.Context, key string) (store.NoticePost, error) {
	if l.ReadErr != nil {
		return store.NoticePost{}, l.ReadErr
	}
	return l.Post(key), nil
}

// NoticeAttempt records an attempt at Now unless one is pending.
func (l *NoticeLog) NoticeAttempt(_ context.Context, target, key string) error {
	if l.AttemptErr != nil {
		return l.AttemptErr
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.targets[key] = target
	if p := l.Posts[key]; p.Attempted.IsZero() {
		p.Attempted = l.Now
		l.Posts[key] = p
	}
	return nil
}

// others are the comments recorded for target's notices but key.
func (l *NoticeLog) others(target, key string) []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []int64
	for k, p := range l.Posts {
		if k != key && l.targets[k] == target && p.CommentID != 0 {
			out = append(out, p.CommentID)
		}
	}
	slices.Sort(out)
	return out
}

// WithNoticeLock runs fn with key's record and records the comment it
// returns as key's confirmed post.
func (l *NoticeLog) WithNoticeLock(ctx context.Context, target, key string,
	fn func(context.Context, store.NoticePost) (int64, error)) error {
	l.mu.Lock()
	l.Targets = append(l.Targets, target)
	l.Deadline, l.Bounded = ctx.Deadline()
	l.held = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.held = false
		l.mu.Unlock()
	}()
	if l.OnLock != nil {
		l.OnLock(target)
	}
	rec := l.Post(key)
	rec.Others = l.others(target, key)
	id, err := fn(ctx, rec)
	if err != nil || id <= 0 {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.targets[key] = target
	l.Posts[key] = store.NoticePost{CommentID: id}
	return nil
}
