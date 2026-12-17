package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// stopText is run-a's cancel stop notice.
func stopText(ex *Executor) string {
	return notice.CancelText(ex.Policy.Trigger, []string{"run-a"})
}

// TestNoticeIsRecordedOnTheThread: a notice is recorded on the task's
// thread as Gordon's, its text byte for byte, its detail the notice's
// kind and its key the action's, with no action marker; the task's row
// is not written, and the key alone keeps it from being recorded again.
func TestNoticeIsRecordedOnTheThread(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.CancelStop, "run-a")
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := store.TranscriptRecord{ID: 5001, At: fakeNow, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: gordon, Detail: notice.CancelStop, Body: stopText(ex), Key: a.Key}
	if got := f.thread.recorded(5); len(got) != 1 || got[0] != want {
		t.Fatalf("recorded %+v, want %+v", got, want)
	}
	if strings.Contains(want.Body, "gordon:action") {
		t.Fatal("the notice carries an action marker")
	}
	if len(f.g.writes) != 0 {
		t.Fatalf("task writes %v, want none", f.g.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied by its key", applied, err)
	}
}

// TestUnrecordedNoticeIsRecorded: only Gordon's record of the notice
// (an entry of its key) makes it posted: a comment by Gordon's user on
// Vikunja, with the notice's text, its action marker, a legacy kind
// marker or its HTML form, or a notice Gordon recorded under no key,
// counts for nothing, and the notice is recorded.
func TestUnrecordedNoticeIsRecorded(t *testing.T) {
	a := action.Notice(action.VikunjaTask(5), notice.CancelStop, "run-a")
	cases := []struct {
		name string
		seed func(*Executor, *fake)
	}{
		{"its text on Vikunja", func(ex *Executor, f *fake) { f.thread.comment(5, 7, gordon, stopText(ex)) }},
		{"its HTML on Vikunja", func(ex *Executor, f *fake) {
			f.thread.comment(5, 7, gordon, notice.Markdown(stopText(ex)))
		}},
		{"its action marker", func(_ *Executor, f *fake) {
			f.thread.comment(5, 7, gordon, "<p>x</p><!-- gordon:action="+a.Key+" -->")
		}},
		{"a legacy kind marker", func(_ *Executor, f *fake) {
			f.thread.comment(5, 7, gordon, "<p>x</p><!-- kelos:cancel-stop -->")
		}},
		{"its text recorded under no key", func(ex *Executor, f *fake) {
			f.thread.message(5, store.KindNotice, gordon, stopText(ex))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			c.seed(ex, f)
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if got := f.thread.recorded(5); len(got) != 1 || got[0].Key != a.Key || got[0].Body != stopText(ex) {
				t.Fatalf("recorded %+v, want the notice under its key", got)
			}
		})
	}
}

// recordOnLock records the notice under the action's key on task 5
// (another worker winning the race) before running fn.
type recordOnLock struct {
	f *fake
	a action.Action
}

func (l recordOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	if target != string(action.VikunjaTask(5)) {
		return context.Canceled
	}
	l.f.thread.notice(5, l.a, "x")
	return fn(ctx)
}

// TestNoticeChecksAgainUnderTheLock: a notice of the same intent another
// worker recorded between the first check and the target's lock is the
// dedupe.
func TestNoticeChecksAgainUnderTheLock(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(5), notice.CancelStop, "run-a")
	ex.Lock = recordOnLock{f, a}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.thread.recorded(5); len(got) != 1 || got[0].Body != "x" {
		t.Fatalf("recorded %+v, want only the other worker's notice", got)
	}
}

// TestNoticeErrors: a thread that cannot be read, or a record the store
// refuses, records nothing and returns the error.
func TestNoticeErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name string
		set  func(*Executor, *fake)
	}{
		{"thread read", func(_ *Executor, f *fake) { f.thread.readErr = boom }},
		{"thread messages read", func(_ *Executor, f *fake) { f.thread.commentsErr = boom }},
		{"record", func(_ *Executor, f *fake) { f.thread.writeErr = boom }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			c.set(ex, f)
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.CancelStop, "run-a")); !errors.Is(err, boom) {
				t.Fatalf("Execute = %v, want boom", err)
			}
			if got := f.thread.recorded(5); len(got) != 0 {
				t.Fatalf("recorded %+v, want nothing", got)
			}
		})
	}
}
