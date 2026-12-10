package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// stopText is run-a's stop notice.
func stopText(ex *Executor) string {
	return notice.StopText(ex.Policy.BacklogBucket, ex.Policy.DoingBucket, []string{"run-a"})
}

func noticeLog(ex *Executor) *lifecycletest.NoticeLog { return ex.Notices.(*lifecycletest.NoticeLog) }

// TestNoticeIsRecordedOnTheThread: a notice is recorded on the task's
// thread as Gordon's, its text byte for byte, its detail the notice's
// kind and its key the action's, with no action marker; nothing is
// posted on Vikunja, and the key alone keeps it from being recorded
// again.
func TestNoticeIsRecordedOnTheThread(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := store.TranscriptRecord{ID: 5001, At: fakeNow, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: gordon, Detail: notice.Stop, Body: stopText(ex), Key: a.Key}
	if got := f.thread.recorded(5); len(got) != 1 || got[0] != want {
		t.Fatalf("recorded %+v, want %+v", got, want)
	}
	if strings.Contains(want.Body, "gordon:action") {
		t.Fatal("the notice carries an action marker")
	}
	if len(f.writes) != 0 {
		t.Fatalf("Vikunja writes %v, want none", f.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied by its key", applied, err)
	}
}

// TestNoticePostedOnVikunjaCounts: a notice Gordon's user posted on
// Vikunja before notices were recorded on the thread is not recorded
// again: the comment its post record names, one carrying its action
// marker, or the legacy script's notice of the same intent. The same
// text by anyone else, or Gordon's comment a stale record does not name,
// counts for nothing.
func TestNoticePostedOnVikunjaCounts(t *testing.T) {
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	cases := []struct {
		name   string
		author string
		body   func(*Executor) string
		record store.NoticePost
		posted bool
	}{
		{"its recorded comment", gordon, stopText, store.NoticePost{CommentID: 7}, false},
		{"its marker", gordon, func(*Executor) string { return "<p>x</p>" + notice.ActionMarker(a.Key) }, store.NoticePost{}, false},
		{"the same text unrecorded", gordon, stopText, store.NoticePost{}, true},
		{"another comment recorded", gordon, stopText, store.NoticePost{CommentID: 42}, true},
		{"a pending post's text", gordon, stopText, store.NoticePost{Attempted: fakeNow}, true},
		{"its marker by someone else", "eric", func(*Executor) string { return notice.ActionMarker(a.Key) }, store.NoticePost{}, true},
		{"its comment id by someone else", "eric", stopText, store.NoticePost{CommentID: 7}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			f.thread.comment(5, 7, c.author, c.body(ex))
			noticeLog(ex).Posts[a.Key] = c.record
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if got := len(f.thread.recorded(5)) == 1; got != c.posted {
				t.Fatalf("recorded %v, want %v", got, c.posted)
			}
		})
	}
}

// TestNoticeRecordedWithoutAKeyIsNoPost: a message Gordon recorded is
// found by its key only, never by its id standing for a Vikunja
// comment's: a notice whose post record names comment 5001 is recorded
// even though entry 5001 holds its text.
func TestNoticeRecordedWithoutAKeyIsNoPost(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	id := f.thread.message(5, store.KindNotice, gordon, stopText(ex))
	noticeLog(ex).Posts[a.Key] = store.NoticePost{CommentID: id}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.thread.recorded(5); len(got) != 1 || got[0].Key != a.Key {
		t.Fatalf("recorded %+v, want the notice under its key", got)
	}
}

// recordOnLock records the notice under the action's marker on task 5
// (another worker winning the race) before running fn.
type recordOnLock struct {
	f   *fakeVikunja
	key string
}

func (l recordOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	if target != string(action.VikunjaTask(5)) {
		return context.Canceled
	}
	l.f.thread.comment(5, 7, gordon, notice.ActionMarker(l.key))
	return fn(ctx)
}

// TestNoticeChecksAgainUnderTheLock: a notice of the same intent another
// worker recorded between the first check and the target's lock is the
// dedupe.
func TestNoticeChecksAgainUnderTheLock(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	ex.Lock = recordOnLock{f, a.Key}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.thread.recorded(5); len(got) != 0 {
		t.Fatalf("recorded %+v, want only the other worker's notice", got)
	}
}

// TestNoticeErrors: a thread that cannot be read, a post record that
// cannot be read, or a record the store refuses records nothing and
// returns the error.
func TestNoticeErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name string
		set  func(*Executor, *fakeVikunja)
	}{
		{"thread read", func(_ *Executor, f *fakeVikunja) { f.thread.readErr = boom }},
		{"thread messages read", func(_ *Executor, f *fakeVikunja) { f.thread.commentsErr = boom }},
		{"post record read", func(ex *Executor, _ *fakeVikunja) { noticeLog(ex).ReadErr = boom }},
		{"record", func(_ *Executor, f *fakeVikunja) { f.thread.writeErr = boom }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			c.set(ex, f)
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")); !errors.Is(err, boom) {
				t.Fatalf("Execute = %v, want boom", err)
			}
			if got := f.thread.recorded(5); len(got) != 0 {
				t.Fatalf("recorded %+v, want nothing", got)
			}
		})
	}
}

// TestIsNotice: a comment is the notice its record names by id, or,
// while its post is pending, a comment of exactly its text created since
// the attempt (less the clock skew) that no other notice's record names;
// with no text, only the named comment is.
func TestIsNotice(t *testing.T) {
	const text = "<p>x</p>"
	pending := store.NoticePost{Attempted: fakeNow}
	cases := []struct {
		name    string
		rec     store.NoticePost
		text    string
		id      int64
		body    string
		created time.Time
		want    bool
	}{
		{"its comment", store.NoticePost{CommentID: 7}, "", 7, "anything", fakeNow, true},
		{"another comment", store.NoticePost{CommentID: 7}, text, 8, "<p>y</p>", fakeNow, false},
		{"no record, no comment", store.NoticePost{}, "", 0, text, fakeNow, false},
		{"its pending post", pending, text, 9, text, fakeNow, true},
		{"within the skew", pending, text, 9, text, fakeNow.Add(-AttemptSkew), true},
		{"before the attempt", pending, text, 9, text, fakeNow.Add(-AttemptSkew - time.Second), false},
		{"another text", pending, text, 9, "<p>y</p>", fakeNow, false},
		{"without its text", pending, "", 9, text, fakeNow, false},
		{"another notice's", store.NoticePost{Attempted: fakeNow, Others: []int64{9}}, text, 9, text, fakeNow, false},
	}
	for _, c := range cases {
		if got := IsNotice(c.rec, c.text, c.id, c.body, c.created); got != c.want {
			t.Errorf("%s: IsNotice = %v, want %v", c.name, got, c.want)
		}
	}
}
