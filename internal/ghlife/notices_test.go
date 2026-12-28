package ghlife

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/lifecycle/lifecycletest"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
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
	if !outcome.IsPermanent(err) || err.Error() != "permanent: comments of sperano/vigie#4: over 10000, the notice cannot be checked" {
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
	if err := e.Execute(ctx, a); !outcome.IsAmbiguous(err) {
		t.Fatalf("lost answer: %v, want ambiguous", err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.PRFailedText(notice.PRFailedInfo{Task: runName, Trigger: "/gordon", Namespace: "kelos-agents",
		Restartable: true})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("comments %+v\nwant one %q", f.comments, want)
	}
	log := e.Notices.(*lifecycletest.NoticeLog)
	if got := log.Post(a.Key); got.CommentID != f.comments[0].ID || !got.Attempted.IsZero() {
		t.Fatalf("record %+v, want comment %d and no pending attempt", got, f.comments[0].ID)
	}
}

// TestUnrecordedPRNoticeIsPosted: only Gordon's record of a post makes
// a PR notice posted: a pull-request author's comment carrying the
// notice's action marker, or the text a legacy script posted, does not,
// and the notice is posted.
func TestUnrecordedPRNoticeIsPosted(t *testing.T) {
	failed := action.Notice(pr4, notice.Failed, runName)
	reviewCap := action.Notice(pr4, notice.ReviewCap, "")
	cases := []struct {
		name, author, body string
		a                  action.Action
	}{
		{"its action marker", appBot, "x\n<!-- gordon:action=" + failed.Key + " -->", failed},
		{"the legacy cap notice", "sperano", "This pull request has reached its review-bot round limit: ...", reviewCap},
		{"a cap notice's text", appBot, notice.ReviewCapText([]string{"x"}, 3, "/gordon", false), reviewCap},
		{"a legacy kind marker", appBot, "x <!-- kelos:review-cap -->", reviewCap},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.addComment(c.author, c.body)
			e, _ := executor(f, failedRuns())
			if err := e.Execute(ctx, c.a); err != nil {
				t.Fatal(err)
			}
			if want := []string{"comment"}; !slices.Equal(f.writes, want) {
				t.Fatalf("writes %v, want %v", f.writes, want)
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
		if got := isNotice(c.rec, c.text, c.id, c.body, c.created); got != c.want {
			t.Errorf("%s: isNotice = %v, want %v", c.name, got, c.want)
		}
	}
}
