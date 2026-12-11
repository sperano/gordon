package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const (
	majorRepo = "sperano/hollingsworth"
	majorKey  = "argo-cd@9"
	// majorBody proposes argo-cd 8.6.4 → 9.0.0 without release notes.
	majorBody = "| Package | Type | Update | Change |\n|---|---|---|---|\n" +
		"| [argo-cd](https://x) | | major | `8.6.4` → `9.0.0` |\n\n---\n"
	majorTitle = "Major upgrade: argo-cd 8.6.4 → 9.0.0"
	majorMark  = "gordon:renovate-major=sperano/hollingsworth:argo-cd@9"
	majorURL   = "https://github.com/sperano/hollingsworth/pull/12"
)

// fakePRs serves pull requests by number and records each read as
// repo#number; err answers every read.
type fakePRs struct {
	prs   map[int]event.PullRequest
	err   error
	reads []string
}

func (p *fakePRs) PullRequest(_ context.Context, repo string, number int, withFiles bool) (event.PullRequest, error) {
	if withFiles {
		return event.PullRequest{}, errors.New("files read for a major task")
	}
	p.reads = append(p.reads, repo+"#"+strconv.Itoa(number))
	if p.err != nil {
		return event.PullRequest{}, p.err
	}
	return p.prs[number], nil
}

func majorRule() profile.MajorTask {
	return profile.MajorTask{Repository: majorRepo, ProjectID: 3, Author: profile.RenovateAuthor, Label: profile.RenovateMajor}
}

// majorExecutor creates in Gordon the tasks of the rule's updates, the
// pull request's body body.
func majorExecutor(t *testing.T, body string) (*Executor, *fakePRs, *fakeGordon) {
	t.Helper()
	ex, prs, g, _ := majorWorld(t, body)
	return ex, prs, g
}

// majorWorld is majorExecutor with its Vikunja.
func majorWorld(t *testing.T, body string) (*Executor, *fakePRs, *fakeGordon, *fakeVikunja) {
	t.Helper()
	prs := &fakePRs{prs: map[int]event.PullRequest{12: {Repository: majorRepo, Number: 12, URL: majorURL, Body: body}}}
	f, g := newFake(t), newGordon()
	ex := withGordon(executor(f, nil), g, &fakeStarts{})
	ex.MajorTasks, ex.PRs = []profile.MajorTask{majorRule()}, prs
	return ex, prs, g, f
}

func majorAction(key string) action.Action { return action.MajorTask(3, majorRepo, 12, key) }

// TestCreateMajorTask: the task is created in Gordon, in the backlog,
// as titled and described (with the update's mark), unlabelled and
// assigned to its project's auto-assign agent; the pull request is read
// fresh; once done the action is applied.
func TestCreateMajorTask(t *testing.T) {
	ex, prs, g := majorExecutor(t, majorBody)
	a := majorAction(majorKey)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	id := onlyCreated(t, g)
	wantDesc := `<p>Renovate proposes upgrading <code>argo-cd</code> from <code>8.6.4</code> to <code>9.0.0</code> in ` +
		`<a href="` + majorURL + `">sperano/hollingsworth#12</a>.</p>` + "\n" +
		"<p>The pull request lists no release notes.</p>\n<p><code>" + majorMark + "</code></p>"
	want := gordonTask{createKey: "major-task:" + majorRepo + "/" + majorKey, desc: wantDesc, row: store.TaskRow{Key: id,
		Project: "gordon", Title: majorTitle, Status: store.StatusBacklog, Mode: store.ModeDo, Agent: "claude-opus"}}
	if got := g.get(id); !reflect.DeepEqual(got, want) {
		t.Fatalf("task %+v\nwant %+v", got, want)
	}
	if want := []string{majorRepo + "#12"}; !slices.Equal(prs.reads, want) {
		t.Fatalf("pull request reads %v, want %v", prs.reads, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestCreateMajorTaskWithoutAutoAssign: a project that assigns nothing
// gets its major task unassigned.
func TestCreateMajorTaskWithoutAutoAssign(t *testing.T) {
	ex, _, g := majorExecutor(t, majorBody)
	ex.Projects[0].AutoAssignVariant = ""
	if err := ex.Execute(ctx, majorAction(majorKey)); err != nil {
		t.Fatal(err)
	}
	if got := g.get(onlyCreated(t, g)).row.Agent; got != "" {
		t.Fatalf("agent %q, want none", got)
	}
}

// TestCreateMajorTaskDedupe: the update's task, Gordon's or one Vikunja
// holds with the update's mark that Gordon's user created, done or not,
// creates nothing; a Vikunja task of another major (a longer one
// included), another package, another project, or with the mark pasted
// by another user does not count.
func TestCreateMajorTaskDedupe(t *testing.T) {
	mark := func(m string) string { return "<p><code>" + m + "</code></p>" }
	cases := []struct {
		name    string
		legacy  legacyTask
		creator string
		creates bool
	}{
		{"undone", legacyTask{project: "gordon", desc: mark(majorMark)}, gordon, false},
		{"done", legacyTask{project: "gordon", desc: mark(majorMark), closed: true}, gordon, false},
		{"by another user", legacyTask{project: "gordon", desc: mark(majorMark)}, "alice", true},
		{"older major", legacyTask{project: "gordon", desc: mark("gordon:renovate-major=sperano/hollingsworth:argo-cd@8")}, gordon, true},
		{"longer major", legacyTask{project: "gordon", desc: mark("gordon:renovate-major=sperano/hollingsworth:argo-cd@90")}, gordon, true},
		{"another package", legacyTask{project: "gordon", desc: mark("gordon:renovate-major=sperano/hollingsworth:argo-cd-image@9")}, gordon, true},
		{"another project", legacyTask{project: "other", desc: mark(majorMark)}, gordon, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ex, _, g, f := majorWorld(t, majorBody)
			legacyAt(f, g, 50, tc.creator, tc.legacy)
			a := majorAction(majorKey)
			if applied, err := ex.Recover(ctx, a); err != nil || applied == tc.creates {
				t.Fatalf("Recover = %v, %v, want applied %v", applied, err, !tc.creates)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if n := len(g.ids()); n != map[bool]int{true: 1}[tc.creates] {
				t.Fatalf("%d tasks, want created %v", n, tc.creates)
			}
		})
	}
}

// TestCreateMajorTaskLegacyReadFails: a failed Vikunja read of a task
// Vikunja holds carrying the update's mark creates nothing and is
// retried.
func TestCreateMajorTaskLegacyReadFails(t *testing.T) {
	ex, _, g, f := majorWorld(t, majorBody)
	legacyAt(f, g, 50, gordon, legacyTask{project: "gordon", desc: "<p><code>" + majorMark + "</code></p>"})
	f.refuse["GET /tasks/50"] = true
	if err := ex.Execute(ctx, majorAction(majorKey)); err == nil || worker.IsPermanent(err) || len(g.ids()) != 0 {
		t.Fatalf("Execute = %v, %d tasks; want a retryable failure creating nothing", err, len(g.ids()))
	}
}

// TestCreateMajorTaskRedelivered: the action of the opened delivery and
// that of the labeled one (or a redelivery) create one task.
func TestCreateMajorTaskRedelivered(t *testing.T) {
	ex, _, g := majorExecutor(t, majorBody)
	for range 2 {
		if err := ex.Execute(ctx, majorAction(majorKey)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(g.ids()); n != 1 {
		t.Fatalf("%d tasks, want 1", n)
	}
}

// TestCreateMajorTaskRetargeted: a pull request Renovate retargeted to
// a newer major before the write creates nothing for the old target, and
// the new target's action creates its own task.
func TestCreateMajorTaskRetargeted(t *testing.T) {
	retargeted := "| Package | Change |\n|---|---|\n| argo-cd | `8.6.4` → `10.0.0` |\n"
	ex, _, g := majorExecutor(t, retargeted)
	if err := ex.Execute(ctx, majorAction(majorKey)); err != nil || len(g.ids()) != 0 {
		t.Fatalf("Execute = %v, %d tasks; want none for a dropped target", err, len(g.ids()))
	}
	if err := ex.Execute(ctx, majorAction("argo-cd@10")); err != nil {
		t.Fatal(err)
	}
	if got := g.get(onlyCreated(t, g)).row.Title; got != "Major upgrade: argo-cd 8.6.4 → 10.0.0" {
		t.Fatalf("title %q, want only the new target's", got)
	}
}

// TestCreateMajorTaskRefusals: an action no rule, project or detail
// backs, or with no pull-request reader, rows or store, fails for good;
// a failed read is retried.
func TestCreateMajorTaskRefusals(t *testing.T) {
	edit := func(f func(*action.Action)) action.Action {
		a := majorAction(majorKey)
		f(&a)
		return a
	}
	cases := map[string]action.Action{
		"task target":   edit(func(a *action.Action) { a.Target = action.VikunjaTask(3) }),
		"no rule":       edit(func(a *action.Action) { a.Value = "sperano/vigie" }),
		"other project": action.MajorTask(4, majorRepo, 12, majorKey),
		"no number":     edit(func(a *action.Action) { a.Detail = majorKey }),
		"bad number":    edit(func(a *action.Action) { a.Detail = "x:" + majorKey }),
		"zero number":   edit(func(a *action.Action) { a.Detail = "0:" + majorKey }),
		"no major":      edit(func(a *action.Action) { a.Detail = "12:argo-cd" }),
	}
	for name, a := range cases {
		ex, prs, g := majorExecutor(t, majorBody)
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("%s: Execute = %v, want permanent", name, err)
		}
		if len(g.ids()) != 0 || len(prs.reads) != 0 {
			t.Errorf("%s: tasks %v reads %v", name, g.ids(), prs.reads)
		}
	}
	ex, _, _ := majorExecutor(t, majorBody)
	ex.PRs = nil
	if err := ex.Execute(ctx, majorAction(majorKey)); !worker.IsPermanent(err) || !errors.Is(err, errNoPullRequests) {
		t.Errorf("no reader: %v, want permanent %v", err, errNoPullRequests)
	}
	for name, edit := range map[string]func(*Executor){"no rows": func(ex *Executor) { ex.MajorRows = nil },
		"no store": func(ex *Executor) { ex.Gordon = nil }} {
		ex, _, _ := majorExecutor(t, majorBody)
		edit(ex)
		if err := ex.Execute(ctx, majorAction(majorKey)); !worker.IsPermanent(err) {
			t.Errorf("%s: %v, want permanent", name, err)
		}
	}
	readErr := errors.New("github down")
	ex, _, g := majorExecutor(t, majorBody)
	ex.PRs.(*fakePRs).err = readErr
	if err := ex.Execute(ctx, majorAction(majorKey)); !errors.Is(err, readErr) || worker.IsPermanent(err) || len(g.ids()) != 0 {
		t.Errorf("read failure: %v, want %v, retried", err, readErr)
	}
}

// TestCreateMajorTaskDedupeReadFails: a dedupe read that fails creates
// nothing and is retried.
func TestCreateMajorTaskDedupeReadFails(t *testing.T) {
	ex, _, g := majorExecutor(t, majorBody)
	down := errors.New("db down")
	g.fail = down
	if err := ex.Execute(ctx, majorAction(majorKey)); !errors.Is(err, down) || worker.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retried read failure", err)
	}
}
