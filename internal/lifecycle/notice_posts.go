package lifecycle

import (
	"context"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// Thread is the task's thread in Gordon's transcript: its messages, as
// comments (transcript.Thread), and the entries Gordon records on it.
type Thread interface {
	TaskComments(ctx context.Context, task int64) ([]event.TaskComment, error)
	// RecordKeyedEntry appends an entry unless one of its key is
	// recorded.
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
	TranscriptKeyRecorded(ctx context.Context, key string) (bool, error)
}

// noticeApplied reports a notice already on the task's thread: recorded
// under its key, or one of the same intent (posted). An after-merge
// repost with nothing left to repost is applied too.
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
		if _, pending := pendingMergeSteps(all); !pending {
			return true, nil
		}
	}
	return posted(a, all), nil
}

// posted reports a notice of the same intent as a, under another key,
// that Gordon recorded on the thread: a readiness notice of the same
// head, whatever its payload. Any other notice's key is its intent:
// MERGE REFUSED's included, so each distinct refusal of the owner's
// merge (its key carries GitHub's answer) is reported, not only the
// head's first.
func posted(a action.Action, all []event.TaskComment) bool {
	switch a.Value {
	case notice.Ready, notice.RoundLimit, notice.ChecksMissing, notice.MergeRefused:
		h, err := notice.ParseHead(a.Detail)
		return err == nil && notice.HeadPosted(all, a.Target, a.Value, h)
	}
	return false
}

// postNotice renders the notice and records it on the task's thread,
// keyed by the action, holding the target's lock so two actions of the
// same intent never both record one: a second record of the key (a
// retry after a lost answer) adds nothing.
func (e *Executor) postNotice(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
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
			Kind: store.KindNotice, Author: e.Policy.ServiceUser, Detail: a.Value, Body: text})
	})
}

// recordAgentReply records an agent's reply (post_comment) as its own,
// its Markdown as written.
func (e *Executor) recordAgentReply(ctx context.Context, a action.Action, task int64) error {
	r, err := notice.ParseAgentReply(a.Detail)
	if err != nil {
		return outcome.Permanent(err)
	}
	return e.Thread.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: task, Key: a.Key, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: r.Agent, Body: r.Text})
}
