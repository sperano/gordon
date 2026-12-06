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
	"github.com/sperano/gordon/internal/worker"
)

// stopText is run-a's stop notice.
func stopText(ex *Executor) string {
	return notice.StopText(ex.Policy.BacklogBucket, ex.Policy.DoingBucket, []string{"run-a"})
}

// TestAmbiguousNoticeIsRecovered: a notice whose post landed but whose
// answer was lost is found by its text; the retry posts nothing and
// records the comment.
func TestAmbiguousNoticeIsRecovered(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	f.failNext["PUT "+`^/tasks/(\d+)/comments$`] = true
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("lost answer: %v, want ambiguous", err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	cs := f.comments[5]
	want := stopText(ex)
	if len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want the one stop notice", cs)
	}
	if got := noticeLog(ex).Post(a.Key); got.CommentID != cs[0].ID || !got.Attempted.IsZero() {
		t.Fatalf("record %+v, want comment %d and no pending attempt", got, cs[0].ID)
	}
}

func noticeLog(ex *Executor) *lifecycletest.NoticeLog { return ex.Notices.(*lifecycletest.NoticeLog) }

// TestNoticeRecordsItsComment: a posted notice carries no action marker,
// its comment is recorded, and the record alone keeps it from being
// posted again.
func TestNoticeRecordsItsComment(t *testing.T) {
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
	cs := f.comments[5]
	if len(cs) != 1 || strings.Contains(cs[0].Comment, "gordon:action") {
		t.Fatalf("comments %+v, want one notice without an action marker", cs)
	}
	if got := noticeLog(ex).Post(a.Key); got.CommentID != cs[0].ID {
		t.Fatalf("record %+v, want comment %d", got, cs[0].ID)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied by the recorded comment", applied, err)
	}
}

// TestDeletedNoticeIsPostedAgain: a notice whose recorded comment is gone
// from the task is posted again, as one whose marker comment was deleted
// was.
func TestDeletedNoticeIsPostedAgain(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	noticeLog(ex).Posts[a.Key] = store.NoticePost{CommentID: 42}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if cs := f.comments[5]; len(cs) != 1 || noticeLog(ex).Post(a.Key).CommentID != cs[0].ID {
		t.Fatalf("comments %+v, record %+v, want the notice posted again and recorded", cs, noticeLog(ex).Post(a.Key))
	}
}

// TestPendingAttemptMatchesOnlyItsOwnPost: recovering a pending attempt,
// a comment with the notice's text counts only when Gordon's user wrote
// it, since the attempt (less the clock skew), and it is no other
// notice's recorded comment.
func TestPendingAttemptMatchesOnlyItsOwnPost(t *testing.T) {
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	cases := []struct {
		name    string
		author  string
		created time.Time
		other   bool
		posted  bool
	}{
		{"its post", gordon, fakeNow, false, false},
		{"within the skew", gordon, fakeNow.Add(-AttemptSkew), false, false},
		{"before the attempt", gordon, fakeNow.Add(-AttemptSkew - time.Second), false, true},
		{"by someone else", "eric", fakeNow, false, true},
		{"another notice's", gordon, fakeNow, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			f.comments[5] = []Comment{{ID: 7, Author: User{Username: c.author}, Comment: stopText(ex), Created: c.created}}
			log := noticeLog(ex)
			if c.other {
				log.NoticeAttempt(ctx, string(a.Target), "other") //nolint:errcheck // fake
				log.Posts["other"] = store.NoticePost{CommentID: 7}
			}
			log.Posts[a.Key] = store.NoticePost{Attempted: fakeNow}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if got := len(f.comments[5]) == 2; got != c.posted {
				t.Fatalf("posted %v, want %v (comments %+v)", got, c.posted, f.comments[5])
			}
			if !c.posted && log.Post(a.Key).CommentID != 7 {
				t.Fatalf("record %+v, want the found comment 7", log.Post(a.Key))
			}
		})
	}
}

// TestNoticeLogErrors: a record that cannot be read or an attempt that
// cannot be recorded posts nothing and returns the error.
func TestNoticeLogErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name string
		set  func(*lifecycletest.NoticeLog)
	}{
		{"read", func(l *lifecycletest.NoticeLog) { l.ReadErr = boom }},
		{"attempt", func(l *lifecycletest.NoticeLog) { l.AttemptErr = boom }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			c.set(noticeLog(ex))
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")); !errors.Is(err, boom) {
				t.Fatalf("Execute = %v, want boom", err)
			}
			if len(f.comments[5]) != 0 {
				t.Fatalf("comments %+v, want none", f.comments[5])
			}
		})
	}
}

// lockFreeRuns refuses a run read made while the notice lock is held.
type lockFreeRuns struct {
	runs
	log *lifecycletest.NoticeLog
}

func (r lockFreeRuns) RunInfo(ctx context.Context, name string) (store.RunInfo, error) {
	if r.log.Held() {
		return store.RunInfo{}, errors.New("run read under the target lock")
	}
	return r.runs.RunInfo(ctx, name)
}

// TestNoticeReadsRunsOutsideTheLock: the start notice reads its run
// before taking the target lock (whose transaction holds a pool
// connection), and posts under a deadline.
func TestNoticeReadsRunsOutsideTheLock(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	log := noticeLog(ex)
	ex.Runs = lockFreeRuns{runs: startRun(), log: log}
	before := time.Now()
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.Start, runName)); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	if len(f.comments[5]) != 1 {
		t.Fatalf("%d comments, want one notice", len(f.comments[5]))
	}
	// The deadline is set between before and after (monotonic readings).
	if !log.Bounded {
		t.Fatal("lock context has no deadline, want one")
	}
	if lo, hi := before.Add(noticeLockTimeout), after.Add(noticeLockTimeout); log.Deadline.Before(lo) || log.Deadline.After(hi) {
		t.Fatalf("lock deadline %v, want between %v and %v", log.Deadline, lo, hi)
	}
}

// TestNoticeChecksAgainUnderTheLock: a notice another worker posted
// between the first check and the lock, its comment not yet recorded,
// is not posted twice.
func TestNoticeChecksAgainUnderTheLock(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	noticeLog(ex).OnLock = func(string) {
		f.mu.Lock()
		f.comments[5] = append(f.comments[5], Comment{ID: 99, Author: User{Username: gordon},
			Comment: stopText(ex), Created: fakeNow})
		f.mu.Unlock()
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.comments[5]) != 1 {
		t.Fatalf("Execute = %v, %d comments, want only the other worker's", err, len(f.comments[5]))
	}
}

// TestMarkedNoticeCounts: a notice posted with its action marker, before
// Gordon recorded its posts, is not posted again.
func TestMarkedNoticeCounts(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.Stop, "run-a")
	f.comments[5] = []Comment{{ID: 1, Author: User{Username: gordon}, Comment: "<p>x</p>" + notice.ActionMarker(a.Key)}}
	if err := ex.Execute(ctx, a); err != nil || len(f.comments[5]) != 1 {
		t.Fatalf("Execute = %v, %d comments, want none added", err, len(f.comments[5]))
	}
}
