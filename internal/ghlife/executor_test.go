package ghlife

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

var (
	ctx = context.Background()
	pr4 = action.PullRequest("sperano/vigie", 4)
)

func react() action.Action {
	a := action.New(action.React, action.GitHubComment("sperano/vigie", "c", 77), "eyes")
	a.Detail = "IC_77"
	return a
}

func TestReactionOnceAndRecovered(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	f.failNext["react"] = true
	err := e.Execute(ctx, react())
	if !worker.IsAmbiguous(err) {
		t.Fatalf("a 500 after the mutation is %v, want ambiguous", err)
	}
	if ok, err := e.Recover(ctx, react()); !ok || err != nil {
		t.Fatalf("recover %v %v, want the reaction found", ok, err)
	}
	if err := e.Execute(ctx, react()); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); !slices.Equal(got, []string{"react IC_77"}) {
		t.Errorf("writes %v, want one reaction", got)
	}
	if !slices.Equal(f.tokens[:1], []string{"vigie:pull_requests"}) {
		t.Errorf("reaction token scopes %v, want pull_requests only", f.tokens)
	}
	noNode := react()
	noNode.Detail = ""
	if err := e.Execute(ctx, noNode); !worker.IsPermanent(err) {
		t.Errorf("reaction without a node: %v, want permanent", err)
	}
}

// TestReactionByAnotherUserIsNotTheApps: 👀 from someone else on the
// comment is no reaction of the App's; it still reacts.
func TestReactionByAnotherUserIsNotTheApps(t *testing.T) {
	f := newFake(t)
	f.othersEyes["IC_77"] = true
	e, _ := executor(f, nil)
	if ok, err := e.Recover(ctx, react()); ok || err != nil {
		t.Fatalf("recover %v %v, want no reaction of the App's", ok, err)
	}
	if err := e.Execute(ctx, react()); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); !slices.Equal(got, []string{"react IC_77"}) {
		t.Errorf("writes %v, want the App's reaction", got)
	}
}

func TestDraftConvertsOnce(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	draft := action.New(action.ConvertDraft, pr4, "")
	if ok, err := e.Recover(ctx, draft); ok || err != nil {
		t.Fatalf("recover %v %v before the conversion, want not applied", ok, err)
	}
	for range 2 {
		if err := e.Execute(ctx, draft); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wrote(); !slices.Equal(got, []string{"draft " + prNode}) {
		t.Errorf("writes %v, want one conversion", got)
	}
	if !slices.Contains(f.tokens, "vigie:contents,pull_requests") {
		t.Errorf("token scopes %v: the conversion needs contents", f.tokens)
	}
}

func TestDraftLeavesADraftAlone(t *testing.T) {
	f := newFake(t)
	f.draft = true
	e, _ := executor(f, nil)
	if err := e.Execute(ctx, action.New(action.ConvertDraft, pr4, "")); err != nil {
		t.Fatal(err)
	}
	if got := f.wrote(); len(got) != 0 {
		t.Errorf("writes %v on a draft, want none", got)
	}
}

// TestRetiredDraftLabelIsDoneWithoutAWrite: an add-label an earlier
// release queued with its draft conversion is done without a write, and
// the conversion waiting for it still drafts the pull request.
func TestRetiredDraftLabelIsDoneWithoutAWrite(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	label := action.New(action.AddLabel, pr4, "kelos:follow-up")
	draft := action.New(action.ConvertDraft, pr4, "").WaitFor(label)
	if ok, err := e.Recover(ctx, label); !ok || err != nil {
		t.Fatalf("recover %v %v, want applied", ok, err)
	}
	for _, a := range []action.Action{label, draft} {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wrote(); !slices.Equal(got, []string{"draft " + prNode}) || len(f.labels) != 0 {
		t.Errorf("writes %v, labels %v; want the conversion alone", got, f.labels)
	}
}

func TestRemoveLabel(t *testing.T) {
	f := newFake(t)
	f.labels = []string{"kelos:fix-suggestions", "other"}
	e, _ := executor(f, nil)
	a := action.New(action.RemoveLabel, pr4, "kelos:fix-suggestions")
	for range 2 {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.wrote(); !slices.Equal(got, []string{"unlabel kelos:fix-suggestions"}) || !slices.Equal(f.labels, []string{"other"}) {
		t.Errorf("writes %v labels %v", got, f.labels)
	}
	// Removed by someone between the read and the write: a 404 is done.
	if err := e.removeLabel(ctx, a, Target{Repo: Repo{owner, repoNm}, Kind: "pull", N: 4}); err != nil {
		t.Errorf("label gone meanwhile: %v", err)
	}
}

func TestSkippedChecks(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	a := action.New(action.SkippedChecks, pr4, "review/pr-challenger@0123abcd")
	a.Detail = "author:renovate[bot]"
	for range 2 {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	runs := f.checks["0123abcd"]
	if len(runs) != 1 {
		t.Fatalf("%d check runs, want 1", len(runs))
	}
	out := runs[0]["output"].(map[string]any)
	if runs[0]["conclusion"] != "skipped" || runs[0]["status"] != "completed" || out["title"] != "Not reviewed" ||
		out["summary"] != "Pull requests opened by `renovate[bot]` are not reviewed. This check is skipped so that the required `review/pr-challenger` check does not hold the merge." {
		t.Errorf("check run %v", runs[0])
	}
	// A label skip queued before the switch to branches still posts.
	legacy := a
	legacy.Detail = "label:kelos:no-review"
	legacy.Value = "review/x@0badc0de"
	if err := e.Execute(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if lr := f.checks["0badc0de"]; len(lr) != 1 || lr[0]["output"].(map[string]any)["summary"] != "Pull requests labelled `kelos:no-review` are not reviewed. This check is skipped so that the required `review/x` check does not hold the merge." {
		t.Errorf("label check runs %v", lr)
	}
	if got := SkippedSummary("review/x", "branch", "onboard/"); got != "Pull requests from a `onboard/` branch are not reviewed. This check is skipped so that the required `review/x` check does not hold the merge." {
		t.Errorf("branch summary %q", got)
	}
	bad := a
	bad.Detail = "nothing"
	bad.Value = "review/x@feedbeef"
	if err := e.Execute(ctx, bad); !worker.IsPermanent(err) {
		t.Errorf("bad reason: %v, want permanent", err)
	}
}

// TestSkippedCheckPostedOverAFailedRun: a review run that concluded
// failure on the head is no skip; the skip is posted over it, so the
// required check does not hold the merge.
func TestSkippedCheckPostedOverAFailedRun(t *testing.T) {
	f := newFake(t)
	f.checks["0123abcd"] = []map[string]any{{"name": "review/pr-challenger", "status": "completed", "conclusion": "failure"}}
	e, _ := executor(f, nil)
	a := action.New(action.SkippedChecks, pr4, "review/pr-challenger@0123abcd")
	a.Detail = "branch:image-build/"
	if applied, err := e.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover over a failed run = %v, %v; want not applied", applied, err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := []string{"check review/pr-challenger@0123abcd"}; !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	if applied, err := e.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after the skip = %v, %v; want applied", applied, err)
	}
}

const runName = "pr-followup-vigie-4-c77"

func runs() fakeRuns {
	return fakeRuns{runName: store.RunInfo{Name: runName, Family: run.PRFollowUp, Model: "claude-opus-5-5",
		Effort: "high", TaskUID: "uid-1", Identity: run.Identity{Family: run.PRFollowUp, PR: 4, HeadRef: "kelos/vikunja-5"}}}
}

func start() action.Action { return action.Notice(pr4, notice.Start, runName) }

func TestStartNoticeOnAPublicRepository(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, runs())
	for range 2 {
		if err := e.Execute(ctx, start()); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.comments) != 1 {
		t.Fatalf("%d comments, want 1", len(f.comments))
	}
	want := notice.PRStartText(notice.PRStartInfo{Task: runName, Model: "claude-opus-5-5", Effort: "high"})
	if f.comments[0].Body != want {
		t.Errorf("notice\n%q\nwant\n%q", f.comments[0].Body, want)
	}
	if n := e.Notices.(*lifecycletest.NoticeLog); !slices.Equal(n.Targets, []string{string(pr4)}) {
		t.Errorf("locks %v, want the PR's once", n.Targets)
	}
}

func TestStartNoticeOnAPrivateRepositoryLinks(t *testing.T) {
	f := newFake(t)
	f.private = true
	e, _ := executor(f, runs())
	if err := e.Execute(ctx, start()); err != nil {
		t.Fatal(err)
	}
	want := notice.PRStartText(notice.PRStartInfo{Task: runName, Model: "claude-opus-5-5", Effort: "high",
		TaskURL: "https://gordon.example/tasks/41"})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Errorf("comments %+v\nwant one %q", f.comments, want)
	}
}

// TestStartNoticeLinksAGordonBranchsTask: a run on a kelos/task-<id>
// branch links the task page of that Gordon id, with no row read; one
// whose identity keys its task by its Gordon id links that page too.
func TestStartNoticeLinksAGordonBranchsTask(t *testing.T) {
	want := notice.PRStartText(notice.PRStartInfo{Task: runName, Model: "claude-opus-5-5", Effort: "high",
		TaskURL: "https://gordon.example/tasks/900"})
	for name, set := range map[string]func(*run.Identity){
		"branch":   func(id *run.Identity) { id.HeadRef = "kelos/task-900" },
		"identity": func(id *run.Identity) { id.TaskID, id.GordonTaskID, id.HeadRef = 5, 900, "feature/x" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.private = true
			rs := runs()
			r := rs[runName]
			set(&r.Identity)
			rs[runName] = r
			e, _ := executor(f, rs)
			if err := e.Execute(ctx, start()); err != nil || len(f.comments) != 1 || f.comments[0].Body != want {
				t.Fatalf("%v, comments %+v; want one %q", err, f.comments, want)
			}
		})
	}
}

// TestStartNoticeWaitsForTheVisibility: a failed visibility read posts
// nothing, so the action retries and the retry posts the linked notice.
func TestStartNoticeWaitsForTheVisibility(t *testing.T) {
	f := newFake(t)
	f.private = true
	e, _ := executor(f, runs())
	f.failNext["repo"] = true
	var st *ErrStatus
	if err := e.Execute(ctx, start()); !errors.As(err, &st) || st.Status != http.StatusInternalServerError ||
		len(f.comments) != 0 {
		t.Fatalf("failed visibility read: %v, %d comments", err, len(f.comments))
	}
	want := notice.PRStartText(notice.PRStartInfo{Task: runName, Model: "claude-opus-5-5", Effort: "high",
		TaskURL: "https://gordon.example/tasks/41"})
	if err := e.Execute(ctx, start()); err != nil || len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("retry: %v, comments %+v; want one %q", err, f.comments, want)
	}
}

// TestStartNoticeLinksOnlyItsTask: on a private repository, a run whose
// branch names no task, or a task without a row, gets no link; a failed
// read of the task row posts nothing, so the action retries. A public
// repository's notice reads no row, so a failing one does not hold it.
func TestStartNoticeLinksOnlyItsTask(t *testing.T) {
	bare := notice.PRStartText(notice.PRStartInfo{Task: runName, Model: "claude-opus-5-5", Effort: "high"})
	for name, ref := range map[string]string{"no task branch": "feature/x", "no task row": "kelos/vikunja-9"} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.private = true
			rs := runs()
			r := rs[runName]
			r.Identity.HeadRef = ref
			rs[runName] = r
			e, _ := executor(f, rs)
			if err := e.Execute(ctx, start()); err != nil || len(f.comments) != 1 || f.comments[0].Body != bare {
				t.Fatalf("%v, comments %+v; want one %q", err, f.comments, bare)
			}
		})
	}
	f := newFake(t)
	f.private = true
	e, _ := executor(f, runs())
	readErr := errors.New("db down")
	e.Links.Tasks = taskIDs{err: readErr}
	if err := e.Execute(ctx, start()); !errors.Is(err, readErr) || len(f.comments) != 0 {
		t.Fatalf("failed task read: %v, %d comments", err, len(f.comments))
	}
	f.private = false
	if err := e.Execute(ctx, start()); err != nil || len(f.comments) != 1 || f.comments[0].Body != bare {
		t.Fatalf("public with a failing task read: %v, comments %+v; want one %q", err, f.comments, bare)
	}
}

func TestAmbiguousNoticeIsNotRecoveredNorPostedTwice(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, runs())
	f.failNext["comment"] = true
	if err := e.Execute(ctx, start()); !worker.IsAmbiguous(err) {
		t.Fatalf("a 500 after posting is %v, want ambiguous", err)
	}
	if ok, err := e.Recover(ctx, start()); ok || err != nil {
		t.Fatalf("recover %v %v, want false: only the check under the lock matches the text", ok, err)
	}
	if err := e.Execute(ctx, start()); err != nil {
		t.Fatal(err)
	}
	if len(f.comments) != 1 {
		t.Fatalf("comments %+v, want the one ambiguous post", f.comments)
	}
}

func TestLegacyNoticeCountsOnlyFromAnAuthor(t *testing.T) {
	f := newFake(t)
	legacy := "BACK ON THE CASE!\n\n" + "<!-- kelos:start task=" + runName + " -->"
	f.addComment("mallory", legacy)
	e, _ := executor(f, runs())
	if ok, _ := e.Recover(ctx, start()); ok {
		t.Fatal("a stranger's copy of the legacy marker suppressed the notice")
	}
	f.addComment("sperano", legacy)
	if ok, err := e.Recover(ctx, start()); !ok || err != nil {
		t.Errorf("the legacy start comment of the run was not recognised: %v", err)
	}
	if ok, _ := e.Recover(ctx, action.Notice(pr4, notice.Start, "pr-followup-vigie-4-c78")); ok {
		t.Error("another run's start comment counted")
	}
}

func TestCapNotices(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	e.Policy.MaxRoundsPerPR = 50
	for _, a := range []action.Action{action.Notice(pr4, notice.ReviewCap, ""), action.Notice(pr4, notice.SuggestionsCap, "")} {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	p := e.Policy
	want := []string{notice.ReviewCapText([]string{"cubic-dev-ai[bot]", "gordon-cole-ai[bot]"}, 50, "/gordon"),
		notice.SuggestionsCapText(p.SuggestionsMaxRounds, "/gordon")}
	for i, w := range want {
		if f.comments[i].Body != w {
			t.Errorf("notice %d:\n%s\nwant\n%s", i, f.comments[i].Body, w)
		}
	}
	// A cap notice the legacy script posted is not repeated.
	g := newFake(t)
	g.addComment(appBot, notice.ReviewCapText([]string{"x"}, 3, "/gordon"))
	e2, _ := executor(g, nil)
	if err := e2.Execute(ctx, action.Notice(pr4, notice.ReviewCap, "")); err != nil || len(g.wrote()) != 0 {
		t.Errorf("legacy cap notice repeated: %v %v", err, g.wrote())
	}
}

func TestTargetsAndKindsRefused(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	for _, a := range []action.Action{
		action.New(action.AddLabel, action.VikunjaTask(4), "x"),
		action.New(action.AddLabel, "github/sperano/vigie/pull/x", "x"),
		action.New(action.AddLabel, "github/../vigie/pull/4", "x"),
		action.New(action.AddLabel, action.GitHubComment("sperano/vigie", "c", 7), "x"),
		action.New(action.MarkDone, pr4, ""),
		action.Notice(pr4, "unknown", ""),
	} {
		if err := e.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("%s %s: %v, want permanent", a.Kind, a.Target, err)
		}
	}
}
