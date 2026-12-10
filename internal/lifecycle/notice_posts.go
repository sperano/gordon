package lifecycle

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// NoticeLog is Gordon's record of the notices it posted on Vikunja, by
// action key (the store's), before it recorded them on the task's
// thread: what tells such a notice apart.
type NoticeLog interface {
	// NoticePost reads the record of the notice key.
	NoticePost(ctx context.Context, key string) (store.NoticePost, error)
}

// Thread is the task's thread in Gordon's transcript: its messages, as
// comments (transcript.Thread), and the entries Gordon records on it.
type Thread interface {
	TaskComments(ctx context.Context, task int64) ([]event.TaskComment, error)
	// RecordKeyedEntry appends an entry unless one of its key is
	// recorded.
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
	TranscriptKeyRecorded(ctx context.Context, key string) (bool, error)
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

// noticeApplied reports a notice already on the task's thread: recorded
// under its key, or found among the thread's notices (posted). An
// after-merge repost with nothing left to repost is applied too.
func (e *Executor) noticeApplied(ctx context.Context, a action.Action) (bool, error) {
	if ok, err := e.Thread.TranscriptKeyRecorded(ctx, a.Key); err != nil || ok {
		return ok, err
	}
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	all, err := e.comments(ctx, id)
	if err != nil {
		return false, err
	}
	if a.Value == notice.MergeSteps {
		if _, pending := e.pendingMergeSteps(all); !pending {
			return true, nil
		}
	}
	return e.posted(ctx, a, all)
}

// posted reports a notice of Gordon's on the thread that stands for a:
// one of the same intent, whichever decision recorded it (the legacy
// script's kinds and links: a chain-started notice of the same subtask),
// or one Gordon's user posted on Vikunja before notices were recorded on
// the thread: the comment a's post record names, or one carrying a's
// action marker.
func (e *Executor) posted(ctx context.Context, a action.Action, all []event.TaskComment) (bool, error) {
	rec, err := e.Notices.NoticePost(ctx, a.Key)
	if err != nil {
		return false, err
	}
	marker := notice.ActionMarker(a.Key)
	posted := notice.Trusted(all, e.Policy.VikunjaServiceUser)
	if a.Value == notice.AgentReply { // its own posts are no notices
		posted = notice.ByService(all, e.Policy.VikunjaServiceUser)
	}
	for _, c := range posted {
		onVikunja := c.ID != 0 && (IsNotice(rec, "", c.ID, c.Body, c.Created) || strings.Contains(c.Body, marker))
		if onVikunja || e.legacyPosted(a, c.Body) {
			return true, nil
		}
	}
	return false, nil
}

// postNotice renders the notice and records it on the task's thread,
// keyed by the action, holding the target's lock so two actions of the
// same intent never both record one: a second record of the key (a
// retry after a lost answer) adds nothing.
func (e *Executor) postNotice(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if a.Value == notice.Queued {
		if held, err := e.heldNotice(ctx, a); err != nil || !held {
			return err
		}
	}
	if a.Value == notice.AgentReply {
		return e.recordAgentReply(ctx, a, id)
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		// Checked again under the lock: another action of the same
		// intent (another key) may have recorded its notice since.
		if ok, err := e.noticeApplied(ctx, a); err != nil || ok {
			return err
		}
		text, err := e.render(ctx, a, id)
		if err != nil || text == "" { // "": no after-merge steps to repost
			return err
		}
		return e.Thread.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: id, Key: a.Key, Source: store.SourceGordon,
			Kind: store.KindNotice, Author: e.Policy.VikunjaServiceUser, Detail: a.Value, Body: text})
	})
}

// recordAgentReply records an agent's reply (post_comment) as its own,
// its Markdown as written.
func (e *Executor) recordAgentReply(ctx context.Context, a action.Action, task int64) error {
	r, err := notice.ParseAgentReply(a.Detail)
	if err != nil {
		return worker.Permanent(err)
	}
	return e.Thread.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: task, Key: a.Key, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: r.Agent, Body: r.Text})
}
