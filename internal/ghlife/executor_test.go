package ghlife

import (
	"context"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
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
	if !outcome.IsAmbiguous(err) {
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
	if err := e.Execute(ctx, noNode); !outcome.IsPermanent(err) {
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
	if got := SkippedSummary("review/x", "base", "0123456789abcdef"); got != "This push only brought in the base branch, and `review/x` passed on the reviewed head `01234567`. This check is skipped so that the required `review/x` check does not hold the merge." {
		t.Errorf("base summary %q", got)
	}
	bad := a
	bad.Detail = "nothing"
	bad.Value = "review/x@feedbeef"
	if err := e.Execute(ctx, bad); !outcome.IsPermanent(err) {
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
		Effort: "high", TaskUID: "uid-1", Identity: run.Identity{Family: run.PRFollowUp, PR: 4, HeadRef: "kelos/task-5"}}}
}

func start() action.Action { return action.Notice(pr4, notice.Start, runName) }

// TestStartNoticeIsNoLongerPosted: a start notice queued on a pull
// request before Gordon stopped posting them counts as done: it reads
// nothing, posts nothing and takes no lock.
func TestStartNoticeIsNoLongerPosted(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, runs())
	if ok, err := e.Recover(ctx, start()); !ok || err != nil {
		t.Fatalf("Recover = %v, %v; want applied", ok, err)
	}
	if err := e.Execute(ctx, start()); err != nil {
		t.Fatal(err)
	}
	if len(f.comments) != 0 || len(f.writes) != 0 || len(f.tokens) != 0 {
		t.Fatalf("comments %+v, writes %v, tokens %v; want no GitHub call", f.comments, f.writes, f.tokens)
	}
	if n := e.Notices.(*lifecycletest.NoticeLog); len(n.Targets) != 0 {
		t.Errorf("locks %v, want none", n.Targets)
	}
}

// TestAmbiguousNoticeIsNotRecoveredNorPostedTwice: Recover, without the
// text, cannot match an ambiguous post; the retry under the lock does.
func TestAmbiguousNoticeIsNotRecoveredNorPostedTwice(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, failedRuns())
	a := action.Notice(pr4, notice.Failed, runName)
	f.failNext["comment"] = true
	if err := e.Execute(ctx, a); !outcome.IsAmbiguous(err) {
		t.Fatalf("a 500 after posting is %v, want ambiguous", err)
	}
	if ok, err := e.Recover(ctx, a); ok || err != nil {
		t.Fatalf("recover %v %v, want false: only the check under the lock matches the text", ok, err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(f.comments) != 1 {
		t.Fatalf("comments %+v, want the one ambiguous post", f.comments)
	}
}

// TestConflictStartedNotice: a conflict run's start posts its short
// notice once, naming the run; Recover then finds the recorded post.
func TestConflictStartedNotice(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	a := action.Notice(pr4, notice.ConflictStarted, runName)
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Recover(ctx, a); !ok || err != nil {
		t.Fatalf("Recover = %v, %v; want applied", ok, err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(f.comments) != 1 || f.comments[0].Body != notice.ConflictStartedText(runName) {
		t.Fatalf("comments %+v, want the one conflict-started notice", f.comments)
	}
}

func TestCapNotices(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	e.Policy.MaxRoundsPerPR = 50
	for _, a := range []action.Action{action.Notice(pr4, notice.ReviewCap, ""), action.Notice(pr4, notice.SuggestionsCap, ""),
		action.Notice(pr4, notice.CICap, ""), action.Notice(pr4, notice.ReviewCap, notice.ReviewCapWithCI),
		action.Notice(pr4, notice.ReviewCap, notice.ReviewCapWithThreads),
		action.Notice(pr4, notice.ReviewCap, notice.ReviewCapWithCIAndThreads)} {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	p := e.Policy
	bots := []string{"cubic-dev-ai[bot]", "gordon-cole-ai[bot]"}
	want := []string{notice.ReviewCapText(bots, 50, "/gordon", ""),
		notice.SuggestionsCapText(p.SuggestionsMaxRounds, "/gordon"), notice.CICapText(50, "/gordon"),
		notice.ReviewCapText(bots, 50, "/gordon", notice.ReviewCapWithCI),
		notice.ReviewCapText(bots, 50, "/gordon", notice.ReviewCapWithThreads),
		notice.ReviewCapText(bots, 50, "/gordon", notice.ReviewCapWithCIAndThreads)}
	if len(f.comments) != len(want) {
		t.Fatalf("%d comments, want %d", len(f.comments), len(want))
	}
	for i, w := range want {
		if f.comments[i].Body != w {
			t.Errorf("notice %d:\n%s\nwant\n%s", i, f.comments[i].Body, w)
		}
	}
}

func TestTargetsAndKindsRefused(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, nil)
	for _, a := range []action.Action{
		action.New(action.AddLabel, action.Task(4), "x"),
		action.New(action.AddLabel, "github/sperano/vigie/pull/x", "x"),
		action.New(action.AddLabel, "github/../vigie/pull/4", "x"),
		action.New(action.AddLabel, action.GitHubComment("sperano/vigie", "c", 7), "x"),
		action.New(action.MarkDone, pr4, ""),
		action.Notice(pr4, "unknown", ""),
		action.Notice(pr4, notice.ConflictStarted, ""),
	} {
		if err := e.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Errorf("%s %s: %v, want permanent", a.Kind, a.Target, err)
		}
	}
}
