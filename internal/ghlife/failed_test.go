package ghlife

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const conflictRun = "pr-0123abcd-conflict-4-89abcdef-01234567"

func failedRuns() fakeRuns {
	r := runs()
	r[conflictRun] = store.RunInfo{Name: conflictRun, Family: run.PRConflict, TaskUID: "uid-2",
		Identity: run.Identity{Family: run.PRConflict, TaskID: 7}}
	return r
}

// TestFailedNotices: a failed PR run's notice quotes its Task's message
// and links its task's page only on a private repository, tells a conflict's retry
// from a follow-up's, and is posted once.
func TestFailedNotices(t *testing.T) {
	message := func(_ context.Context, name string) (string, error) { return "backoff limit of " + name, nil }
	cases := []struct {
		name    string
		run     string
		private bool
		drafted bool
		want    notice.PRFailedInfo
	}{
		{"public follow-up", runName, false, false, notice.PRFailedInfo{Task: runName, Trigger: "/gordon", Namespace: "kelos-agents"}},
		// Gordon drafted the pull request: the notice says it stays one.
		{"follow-up leaving Gordon's draft", runName, false, true, notice.PRFailedInfo{Task: runName, Trigger: "/gordon",
			Namespace: "kelos-agents", Drafted: true}},
		{"private conflict", conflictRun, true, true, notice.PRFailedInfo{Task: conflictRun, Message: "backoff limit of " + conflictRun,
			Trigger: "/gordon", Conflict: true, Namespace: "kelos-agents",
			TaskURL: "https://gordon.example/tasks/43"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.private = c.private
			d := newDrafts()
			if c.drafted {
				d.at[4] = d.clock
			}
			e := draftExecutor(f, d, failedRuns())
			e.Messages = message
			a := action.Notice(pr4, notice.Failed, c.run)
			for range 2 {
				if err := e.Execute(ctx, a); err != nil {
					t.Fatal(err)
				}
			}
			want := notice.PRFailedText(c.want)
			if len(f.comments) != 1 || f.comments[0].Body != want {
				t.Fatalf("comments %+v\nwant one %q", f.comments, want)
			}
		})
	}
}

// TestFailedNoticeWaitsForItsReads: a failed message or visibility read
// posts nothing, so the action retries instead of losing the last word;
// without a reader the notice has none.
func TestFailedNoticeWaitsForItsReads(t *testing.T) {
	f := newFake(t)
	f.private = true
	e, _ := executor(f, failedRuns())
	readErr := errors.New("kelos down")
	e.Messages = func(context.Context, string) (string, error) { return "", readErr }
	a := action.Notice(pr4, notice.Failed, runName)
	if err := e.Execute(ctx, a); !errors.Is(err, readErr) || len(f.comments) != 0 {
		t.Fatalf("failed read: %v, %d comments", err, len(f.comments))
	}
	e.Messages = nil
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.PRFailedText(notice.PRFailedInfo{Task: runName, Trigger: "/gordon", Namespace: "kelos-agents",
		TaskURL: "https://gordon.example/tasks/41"})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("comments %+v, want one %q", f.comments, want)
	}
	f.failNext["repo"] = true
	var st *ErrStatus
	if err := e.Execute(ctx, action.Notice(pr4, notice.Failed, conflictRun)); !errors.As(err, &st) ||
		st.Status != http.StatusInternalServerError || len(f.comments) != 1 {
		t.Fatalf("failed visibility read: %v, %d comments", err, len(f.comments))
	}
	if err := e.Execute(ctx, action.Notice(pr4, notice.Failed, "pr-followup-vigie-4-c1")); !errors.Is(err, store.ErrUnknownRun) {
		t.Errorf("unknown run: %v", err)
	}
}

// TestFailedNoticeWaitsForTheTaskRow: on a private repository a failed
// read of the task row posts nothing; a public repository's notice reads
// no row, so a failing one does not hold it.
func TestFailedNoticeWaitsForTheTaskRow(t *testing.T) {
	f := newFake(t)
	f.private = true
	e, _ := executor(f, failedRuns())
	readErr := errors.New("db down")
	e.Links.Tasks = taskIDs{err: readErr}
	a := action.Notice(pr4, notice.Failed, conflictRun)
	if err := e.Execute(ctx, a); !errors.Is(err, readErr) || len(f.comments) != 0 {
		t.Fatalf("failed task read: %v, %d comments", err, len(f.comments))
	}
	f.private = false
	want := notice.PRFailedText(notice.PRFailedInfo{Task: conflictRun, Trigger: "/gordon", Conflict: true,
		Namespace: "kelos-agents"})
	if err := e.Execute(ctx, a); err != nil || len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("public with a failing task read: %v, comments %+v; want one %q", err, f.comments, want)
	}
}

// TestFailedNoticeLinksAGordonKeyedTask: a failed run on a
// kelos/task-<id> branch, or whose identity keys its task by its Gordon
// id, links that Gordon id's task page with no task-row read (a failing
// one would hold the notice).
func TestFailedNoticeLinksAGordonKeyedTask(t *testing.T) {
	want := notice.PRFailedText(notice.PRFailedInfo{Task: conflictRun, Trigger: "/gordon", Conflict: true,
		Namespace: "kelos-agents", TaskURL: "https://gordon.example/tasks/900"})
	for name, set := range map[string]func(*run.Identity){
		"branch":   func(id *run.Identity) { id.TaskID, id.HeadRef = 0, "kelos/task-900" },
		"identity": func(id *run.Identity) { id.TaskID, id.GordonTaskID, id.HeadRef = 7, 900, "feature/x" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.private = true
			rs := failedRuns()
			r := rs[conflictRun]
			set(&r.Identity)
			rs[conflictRun] = r
			e, _ := executor(f, rs)
			e.Links.Tasks = taskIDs{err: errors.New("db down")}
			if err := e.Execute(ctx, action.Notice(pr4, notice.Failed, conflictRun)); err != nil ||
				len(f.comments) != 1 || f.comments[0].Body != want {
				t.Fatalf("%v, comments %+v; want one %q", err, f.comments, want)
			}
		})
	}
}

// TestGaveUpNotice: a PR run's gave-up notice names the limit that
// stopped it and the configured restarts (the default unless set), and
// waits for a failed limit read.
func TestGaveUpNotice(t *testing.T) {
	cases := []struct {
		name string
		max  int
		want int
	}{
		{"default restarts", 0, restart.DefaultMaxRestarts},
		{"configured restarts", 5, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			e, _ := executor(f, failedRuns())
			e.MaxRestarts = c.max
			e.Limits = func(_ context.Context, name string) (string, error) { return "weekly", nil }
			a := action.Notice(pr4, notice.RestartGaveUp, conflictRun)
			for range 2 {
				if err := e.Execute(ctx, a); err != nil {
					t.Fatal(err)
				}
			}
			want := notice.GaveUpText(conflictRun, "weekly", c.want)
			if len(f.comments) != 1 || f.comments[0].Body != want {
				t.Fatalf("comments %+v\nwant one %q", f.comments, want)
			}
		})
	}
	f := newFake(t)
	e, _ := executor(f, failedRuns())
	readErr := errors.New("kelos down")
	e.Limits = func(context.Context, string) (string, error) { return "", readErr }
	if err := e.Execute(ctx, action.Notice(pr4, notice.RestartGaveUp, conflictRun)); !errors.Is(err, readErr) || len(f.comments) != 0 {
		t.Errorf("failed read: %v, %d comments", err, len(f.comments))
	}
	e.Limits = nil
	a := action.Notice(pr4, notice.RestartGaveUp, conflictRun)
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := notice.GaveUpText(conflictRun, "", restart.DefaultMaxRestarts); len(f.comments) != 1 ||
		f.comments[0].Body != want {
		t.Errorf("without a reader: comments %+v, want %q", f.comments, want)
	}
}

// TestFailedNoticeOfARunNamingNoTask: without a Messages reader, a failed
// run that names no task has nothing private to add, so its notice reads
// no repository visibility (a failing read would hold it) and links
// nothing, even on a private repository.
func TestFailedNoticeOfARunNamingNoTask(t *testing.T) {
	f := newFake(t)
	f.private = true
	f.failNext["repo"] = true
	rs := failedRuns()
	r := rs[conflictRun]
	r.Identity.TaskID, r.Identity.HeadRef = 0, "feature/x"
	rs[conflictRun] = r
	e, _ := executor(f, rs)
	want := notice.PRFailedText(notice.PRFailedInfo{Task: conflictRun, Trigger: "/gordon", Conflict: true,
		Namespace: "kelos-agents"})
	if err := e.Execute(ctx, action.Notice(pr4, notice.Failed, conflictRun)); err != nil ||
		len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("%v, comments %+v; want one %q", err, f.comments, want)
	}
	if !f.failNext["repo"] {
		t.Error("the repository visibility was read, want no read")
	}
}
