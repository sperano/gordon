package ghlife

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/worker"
)

// TestNoticeListingAtThePageCap: a PR with exactly as many comments as
// one listing reads is checked and gets its notice; one with more cannot
// be checked, which no retry changes.
func TestNoticeListingAtThePageCap(t *testing.T) {
	f := newFake(t)
	for range maxCommentPages * commentsPerPage {
		f.addComment(appBot, "an earlier notice")
	}
	e, _ := executor(f, failedRuns())
	a := action.Notice(pr4, notice.Failed, runName)
	if err := e.Execute(ctx, a); err != nil {
		t.Fatalf("exactly at the cap: %v, want the notice posted", err)
	}
	if want := []string{"comment"}; !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	f.addComment(appBot, "one more")
	_, err := e.Recover(ctx, a)
	if !worker.IsPermanent(err) || err.Error() != "permanent: comments of sperano/vigie#4: over 10000, the notice cannot be checked" {
		t.Errorf("over the cap: %v, want the permanent over-the-cap refusal", err)
	}
}

// TestAmbiguousNoticeIsRecoveredByText: a PR notice whose post landed but
// whose answer was lost carries no action marker and is found by its
// text; the retry posts nothing and records the comment.
func TestAmbiguousNoticeIsRecoveredByText(t *testing.T) {
	f := newFake(t)
	e, _ := executor(f, failedRuns())
	a := action.Notice(pr4, notice.Failed, runName)
	f.failNext["comment"] = true
	if err := e.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("lost answer: %v, want ambiguous", err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.PRFailedText(notice.PRFailedInfo{Task: runName, Trigger: "/gordon", Namespace: "kelos-agents"})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("comments %+v\nwant one %q", f.comments, want)
	}
	log := e.Notices.(*lifecycletest.NoticeLog)
	if got := log.Post(a.Key); got.CommentID != f.comments[0].ID || !got.Attempted.IsZero() {
		t.Fatalf("record %+v, want comment %d and no pending attempt", got, f.comments[0].ID)
	}
}

// TestMarkedPRNoticeCounts: a PR notice posted with its action marker,
// before Gordon recorded its posts, is not posted again.
func TestMarkedPRNoticeCounts(t *testing.T) {
	f := newFake(t)
	a := action.Notice(pr4, notice.Failed, runName)
	f.addComment(appBot, "x\n"+notice.ActionMarker(a.Key))
	e, _ := executor(f, failedRuns())
	if err := e.Execute(ctx, a); err != nil || len(f.writes) != 0 {
		t.Fatalf("Execute = %v, writes %v, want none", err, f.writes)
	}
}
