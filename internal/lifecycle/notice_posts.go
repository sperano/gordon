package lifecycle

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// NoticeLog is Gordon's record of its notice posts, by action key (the
// store's): notices carry no action marker, so it is what tells a posted
// notice, and an ambiguous post, apart.
type NoticeLog interface {
	// NoticePost reads the record of the notice key.
	NoticePost(ctx context.Context, key string) (store.NoticePost, error)
	// NoticeAttempt records, committed, that key may be posted on
	// target now.
	NoticeAttempt(ctx context.Context, target, key string) error
	// WithNoticeLock runs fn holding target's lock with key's record and
	// the comments of target's other notices, and records the comment fn
	// returns (> 0) as key's post.
	WithNoticeLock(ctx context.Context, target, key string,
		fn func(context.Context, store.NoticePost) (int64, error)) error
}

// AttemptSkew is how far a provider's clock may run behind the
// database's: a comment created up to this long before a post's attempt
// was recorded may still be that post.
const AttemptSkew = time.Minute

// IsNotice reports whether a comment by Gordon's user (id, body,
// created) is the notice rec records, whose text is text: its confirmed
// comment, or, while a post is pending (one whose comment id may never
// have come back), a comment with exactly its text, created since that
// post was attempted, less AttemptSkew, and recorded for none of the
// target's other notices. text "" matches the confirmed comment only.
// Two notices of one text whose posts both went unconfirmed within that
// window are not told apart; the target lock serializes their posts.
func IsNotice(rec store.NoticePost, text string, id int64, body string, created time.Time) bool {
	if rec.CommentID != 0 && id == rec.CommentID {
		return true
	}
	return text != "" && !rec.Attempted.IsZero() && body == text &&
		!created.Before(rec.Attempted.Add(-AttemptSkew)) && !slices.Contains(rec.Others, id)
}

// noticeLockTimeout bounds the check and the post held under a notice's
// target lock, so a slow Vikunja cannot keep the lock's pool connection
// idle in its transaction for longer. A post cut short is ambiguous and
// recovered by its text.
const noticeLockTimeout = time.Minute

// noticeApplied reports a notice already on the task: its recorded
// comment, or one posted before Gordon recorded them. Only the check
// under the lock, which has the text, recovers an ambiguous post.
func (e *Executor) noticeApplied(ctx context.Context, a action.Action) (bool, error) {
	rec, err := e.Notices.NoticePost(ctx, a.Key)
	if err != nil {
		return false, err
	}
	_, ok, err := e.findNotice(ctx, a, rec, "")
	return ok, err
}

// findNotice returns the trusted comment that is the notice (IsNotice,
// or a comment posted before notices were recorded: its action marker,
// or the legacy script's notice of the same intent); ok with no comment
// when an after-merge repost has nothing left to repost.
func (e *Executor) findNotice(ctx context.Context, a action.Action, rec store.NoticePost, text string) (int64, bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return 0, false, err
	}
	all, err := e.comments(ctx, id)
	if err != nil {
		return 0, false, err
	}
	marker := notice.ActionMarker(a.Key)
	posted := notice.Trusted(all, e.Policy.VikunjaServiceUser)
	if a.Value == notice.AgentReply { // its own posts are no notices
		posted = notice.ByService(all, e.Policy.VikunjaServiceUser)
	}
	for _, c := range posted {
		if IsNotice(rec, text, c.ID, c.Body, c.Created) || strings.Contains(c.Body, marker) || e.legacyPosted(a, c.Body) {
			return c.ID, true, nil
		}
	}
	if a.Value == notice.MergeSteps { // nothing left to repost is done
		_, pending := e.pendingMergeSteps(all)
		return 0, !pending, nil
	}
	return 0, false, nil
}

// postNotice renders the notice, records the attempt, then, holding the
// target lock, checks again that it is missing, posts it and records its
// comment. The render (the run's row, the subtasks of a done chain) and
// the attempt happen before the lock: the lock's transaction holds a
// pool connection, and a write needing a second one while every
// connection is so held would wait for ever; the attempt must also
// survive a post whose outcome is lost, which rolls the lock's
// transaction back.
func (e *Executor) postNotice(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if a.Value == notice.Queued {
		if held, err := e.heldNotice(ctx, a); err != nil || !held {
			return err
		}
	}
	text, err := e.render(ctx, a, id)
	if err != nil || text == "" { // "": no after-merge steps to repost
		return err
	}
	if err := e.Notices.NoticeAttempt(ctx, string(a.Target), a.Key); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Notices.WithNoticeLock(ctx, string(a.Target), a.Key, func(ctx context.Context, rec store.NoticePost) (int64, error) {
		if found, ok, err := e.findNotice(ctx, a, rec, text); err != nil || ok {
			return found, err
		}
		c, err := e.W.Comment(ctx, id, text)
		return c.ID, err
	})
}
