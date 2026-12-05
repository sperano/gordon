package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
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

func majorExecutor(f *fakeVikunja, body string) (*Executor, *fakePRs) {
	prs := &fakePRs{prs: map[int]event.PullRequest{12: {Repository: majorRepo, Number: 12, URL: majorURL, Body: body}}}
	ex := executor(f, nil)
	ex.MajorTasks, ex.PRs = []profile.MajorTask{majorRule()}, prs
	return ex, prs
}

func majorAction(key string) action.Action { return action.MajorTask(3, majorRepo, 12, key) }

// majorTask is a task of project 3 carrying a mark.
func majorTask(id int64, title, mark, creator string, done bool) Task {
	return Task{ID: id, ProjectID: 3, Title: title, Done: done, CreatedBy: User{Username: creator},
		Description: "<p><code>" + mark + "</code></p>"}
}

// TestCreateMajorTask: the task is created in the project as titled and
// described, assigned to nobody, unlabelled, in the default bucket; the
// dedupe searches by the package's title text.
func TestCreateMajorTask(t *testing.T) {
	f := pushFake(t)
	ex, prs := majorExecutor(f, majorBody)
	a := majorAction(majorKey)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := pushTasks(f)
	if len(tasks) != 1 {
		t.Fatalf("%d tasks, want 1", len(tasks))
	}
	got := tasks[0]
	wantDesc := `<p>Renovate proposes upgrading <code>argo-cd</code> from <code>8.6.4</code> to <code>9.0.0</code> in ` +
		`<a href="` + majorURL + `">sperano/hollingsworth#12</a>.</p>` + "\n" +
		"<p>The pull request lists no release notes.</p>\n<p><code>" + majorMark + "</code></p>"
	if got.Title != majorTitle || got.Description != wantDesc {
		t.Fatalf("title %q description %q", got.Title, got.Description)
	}
	if len(got.Assignees) != 0 || len(got.Labels) != 0 || f.inBucket(got.ID, 1) != "To-Do" || f.inBucket(got.ID, 3) != "To-Do" {
		t.Fatalf("assignees %+v labels %+v buckets %+v, want none, none, To-Do", got.Assignees, got.Labels, got.Buckets)
	}
	if want := []string{"PUT /projects/3/tasks"}; !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	var sent map[string]json.RawMessage
	if err := json.Unmarshal([]byte(f.createBodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	if _, ok := sent["assignees"]; ok {
		t.Fatalf("create body %s names assignees", f.createBodies[0])
	}
	if want := []string{majorRepo + "#12"}; !slices.Equal(prs.reads, want) {
		t.Fatalf("pull request reads %v, want %v", prs.reads, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if len(f.searches) == 0 {
		t.Fatal("the dedupe searched nothing")
	}
	for _, s := range f.searches {
		if s != "Major upgrade: argo-cd " {
			t.Fatalf("searches %q, want the package's title text", f.searches)
		}
	}
}

// TestCreateMajorTaskDedupe: a task Gordon created with the update's
// mark, done or not, creates nothing; another author's, another major's
// or another package's does not count.
func TestCreateMajorTaskDedupe(t *testing.T) {
	cases := []struct {
		name     string
		existing Task
		creates  bool
	}{
		{"undone", majorTask(50, majorTitle, majorMark, gordon, false), false},
		{"done", majorTask(50, majorTitle, majorMark, gordon, true), false},
		{"edited title keeps the package", majorTask(50, "Major upgrade: argo-cd to 9 (blocked)", majorMark, gordon, false), false},
		{"by another user", majorTask(50, majorTitle, majorMark, "eric", false), true},
		{"older major", majorTask(50, "Major upgrade: argo-cd 7.0.0 → 8.0.0",
			"gordon:renovate-major=sperano/hollingsworth:argo-cd@8", gordon, false), true},
		{"longer major", majorTask(50, "Major upgrade: argo-cd 80.0.0 → 90.0.0",
			"gordon:renovate-major=sperano/hollingsworth:argo-cd@90", gordon, false), true},
		{"another package", majorTask(50, "Major upgrade: argo-cd-image 8 → 9",
			"gordon:renovate-major=sperano/hollingsworth:argo-cd-image@9", gordon, false), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := pushFake(t)
			f.put(tc.existing)
			ex, _ := majorExecutor(f, majorBody)
			a := majorAction(majorKey)
			if applied, err := ex.Recover(ctx, a); err != nil || applied == tc.creates {
				t.Fatalf("Recover = %v, %v, want applied %v", applied, err, !tc.creates)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			want := 1
			if tc.creates {
				want = 2
			}
			if n := len(pushTasks(f)); n != want {
				t.Fatalf("%d tasks, want %d", n, want)
			}
		})
	}
}

// TestCreateMajorTaskRedelivered: the action of the opened delivery and
// that of the labeled one (or a redelivery) create one task.
func TestCreateMajorTaskRedelivered(t *testing.T) {
	f := pushFake(t)
	ex, _ := majorExecutor(f, majorBody)
	for range 2 {
		if err := ex.Execute(ctx, majorAction(majorKey)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(pushTasks(f)); n != 1 {
		t.Fatalf("%d tasks, want 1", n)
	}
}

// TestCreateMajorTaskRetargeted: a pull request Renovate retargeted to
// a newer major before the write creates nothing for the old target, and
// the new target's action creates its own task.
func TestCreateMajorTaskRetargeted(t *testing.T) {
	f := pushFake(t)
	retargeted := "| Package | Change |\n|---|---|\n| argo-cd | `8.6.4` → `10.0.0` |\n"
	ex, _ := majorExecutor(f, retargeted)
	if err := ex.Execute(ctx, majorAction(majorKey)); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v for a dropped target", f.writes)
	}
	if err := ex.Execute(ctx, majorAction("argo-cd@10")); err != nil {
		t.Fatal(err)
	}
	tasks := pushTasks(f)
	if len(tasks) != 1 || tasks[0].Title != "Major upgrade: argo-cd 8.6.4 → 10.0.0" {
		t.Fatalf("tasks %+v, want only the new target's", tasks)
	}
}

// TestCreateMajorTaskRecoversALostCreate: a create whose answer was lost
// is found again by its mark, never created twice.
func TestCreateMajorTaskRecoversALostCreate(t *testing.T) {
	f := pushFake(t)
	f.failNext["PUT ^/projects/(\\d+)/tasks$"] = true
	ex, _ := majorExecutor(f, majorBody)
	a := majorAction(majorKey)
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("Execute = %v, want ambiguous", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if n := len(pushTasks(f)); n != 1 {
		t.Fatalf("%d tasks, want 1", n)
	}
}

// TestCreateMajorTaskRefusals: an action no rule, project or detail
// backs, or with no pull-request reader, fails for good; a failed read
// is retried.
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
		f := pushFake(t)
		ex, prs := majorExecutor(f, majorBody)
		if err := ex.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("%s: Execute = %v, want permanent", name, err)
		}
		if len(f.writes) != 0 || len(prs.reads) != 0 {
			t.Errorf("%s: writes %v reads %v", name, f.writes, prs.reads)
		}
	}
	f := pushFake(t)
	ex, _ := majorExecutor(f, majorBody)
	ex.PRs = nil
	if err := ex.Execute(ctx, majorAction(majorKey)); !worker.IsPermanent(err) || !errors.Is(err, errNoPullRequests) {
		t.Errorf("no reader: %v, want permanent %v", err, errNoPullRequests)
	}
	readErr := errors.New("github down")
	ex, _ = majorExecutor(f, majorBody)
	ex.PRs.(*fakePRs).err = readErr
	if err := ex.Execute(ctx, majorAction(majorKey)); !errors.Is(err, readErr) || worker.IsPermanent(err) {
		t.Errorf("read failure: %v, want %v, retried", err, readErr)
	}
	if len(f.writes) != 0 {
		t.Errorf("writes %v", f.writes)
	}
}

// TestCreateMajorTaskSearchFails: a dedupe search that fails creates
// nothing and is retried.
func TestCreateMajorTaskSearchFails(t *testing.T) {
	f := pushFake(t)
	f.refuseTaskLists = 1
	ex, _ := majorExecutor(f, majorBody)
	err := ex.Execute(ctx, majorAction(majorKey))
	if err == nil || worker.IsPermanent(err) || !strings.Contains(err.Error(), "500") {
		t.Fatalf("Execute = %v, want a retried 500", err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v after a failed search", f.writes)
	}
}
