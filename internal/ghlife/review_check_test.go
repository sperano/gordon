package ghlife

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const (
	reviewRunName = "grdn-41-vigie-pr-review-chal-4-0123abcd"
	reviewHead    = "0123abcd"
	otherHead     = "89abcdef"
	reviewCheckNm = "review/pr-challenger"
	// orphanID is the id of the check run the review left unfinished.
	orphanID = 7
)

// reviewEnded is when the review run ended; the orphaned check started
// before it.
var reviewEnded = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func reviewRuns() fakeRuns {
	return fakeRuns{reviewRunName: store.RunInfo{Name: reviewRunName, Family: run.PRReview, TaskUID: "uid-3",
		Identity: run.Identity{Family: run.PRReview, Reviewer: "pr-challenger", PR: 4, HeadSHA: reviewHead,
			HeadRef: "kelos/vikunja-5"}}}
}

func unfinishedAction() action.Action {
	return action.UnfinishedReview("sperano/vigie", 4, reviewCheckNm, reviewHead, reviewRunName,
		reviewEnded.Format(time.RFC3339))
}

// orphanedFake is pull request 4 on the reviewed head, its review check
// left in progress by the run.
func orphanedFake(t *testing.T) *fakeGitHub {
	f := newFake(t)
	f.head = reviewHead
	f.checks[reviewHead] = []map[string]any{{"id": orphanID, "name": reviewCheckNm, "status": "in_progress",
		"started_at": reviewEnded.Add(-time.Hour).Format(time.RFC3339)}}
	return f
}

func publicNotice() string {
	return notice.ReviewUnfinishedText(notice.ReviewUnfinishedInfo{Task: reviewRunName, Check: reviewCheckNm,
		Trigger: "/gordon", Namespace: "kelos-agents"})
}

// TestReviewCheckCompleted: a check the ended review left unfinished is
// completed as failed, with the notice posted once, however often the
// action runs.
func TestReviewCheckCompleted(t *testing.T) {
	f := orphanedFake(t)
	e, _ := executor(f, reviewRuns())
	a := unfinishedAction()
	for range 2 {
		if err := e.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"comment", "complete 7"}; !slices.Equal(f.wrote(), want) {
		t.Fatalf("writes %v, want %v", f.wrote(), want)
	}
	c := f.checks[reviewHead][0]
	out, _ := c["output"].(map[string]any)
	if c["status"] != "completed" || c["conclusion"] != "failure" || out["title"] != "Reviewer exited without posting" ||
		out["summary"] != "The review run `"+reviewRunName+"` ended without posting its review or completing this check, "+
			"so Gordon marked it failed. Re-review the pull request to review this head again." {
		t.Errorf("check run %v", c)
	}
	if len(f.comments) != 1 || f.comments[0].Body != publicNotice() {
		t.Fatalf("comments %+v, want the public notice", f.comments)
	}
	if applied, err := e.Recover(ctx, a); err != nil || !applied {
		t.Errorf("Recover after the completion = %v, %v; want applied", applied, err)
	}
}

// TestReviewCheckPrivateLink: on a private repository the notice links
// the task's page.
func TestReviewCheckPrivateLink(t *testing.T) {
	f := orphanedFake(t)
	f.private = true
	e, _ := executor(f, reviewRuns())
	if err := e.Execute(ctx, unfinishedAction()); err != nil {
		t.Fatal(err)
	}
	want := notice.ReviewUnfinishedText(notice.ReviewUnfinishedInfo{Task: reviewRunName, Check: reviewCheckNm,
		Trigger: "/gordon", Namespace: "kelos-agents", TaskURL: "https://gordon.example/tasks/41"})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("comments %+v, want %q", f.comments, want)
	}
}

// TestReviewCheckWaitsForVisibility: on a private repository a failed
// visibility read posts nothing and leaves the check unfinished, so the
// retry posts the linked notice once and completes the check.
func TestReviewCheckWaitsForVisibility(t *testing.T) {
	f := orphanedFake(t)
	f.private = true
	f.failNext["repo"] = true
	e, _ := executor(f, reviewRuns())
	a := unfinishedAction()
	var st *ErrStatus
	if err := e.Execute(ctx, a); !errors.As(err, &st) || st.Status != http.StatusInternalServerError {
		t.Fatalf("failed visibility read: %v", err)
	}
	if len(f.wrote()) != 0 || f.checks[reviewHead][0]["status"] != "in_progress" {
		t.Fatalf("writes %v, check %v; want none and the check in progress", f.wrote(), f.checks[reviewHead][0])
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.ReviewUnfinishedText(notice.ReviewUnfinishedInfo{Task: reviewRunName, Check: reviewCheckNm,
		Trigger: "/gordon", Namespace: "kelos-agents", TaskURL: "https://gordon.example/tasks/41"})
	if len(f.comments) != 1 || f.comments[0].Body != want {
		t.Fatalf("comments %+v, want one %q", f.comments, want)
	}
	if w := []string{"comment", "complete 7"}; !slices.Equal(f.wrote(), w) {
		t.Errorf("writes %v, want %v", f.wrote(), w)
	}
}

// TestReviewCheckRetriedAfterLostCompletion: a completion GitHub applied
// but whose answer is lost recovers as applied; one it did not apply is
// retried, finding the notice and completing the check without posting
// the notice again.
func TestReviewCheckRetriedAfterLostCompletion(t *testing.T) {
	f := orphanedFake(t)
	e, _ := executor(f, reviewRuns())
	a := unfinishedAction()
	f.failNext["complete"] = true
	if err := e.Execute(ctx, a); err == nil {
		t.Fatal("a lost completion succeeded")
	}
	if applied, err := e.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover of an applied completion = %v, %v; want applied", applied, err)
	}
	// The completion did not apply after all.
	f.checks[reviewHead][0]["status"] = "in_progress"
	if applied, err := e.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover of a lost completion = %v, %v; want not applied", applied, err)
	}
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := []string{"comment", "complete 7", "complete 7"}; !slices.Equal(f.wrote(), want) {
		t.Fatalf("writes %v, want %v", f.wrote(), want)
	}
	if len(f.comments) != 1 || f.checks[reviewHead][0]["status"] != "completed" {
		t.Fatalf("%d comments, check %v; want one notice and the check completed", len(f.comments), f.checks[reviewHead][0])
	}
}

// TestReviewCheckNothingToDo: nothing is written when the check is
// completed already, the head moved on, the pull request closed or
// merged, the latest check is a newer review's, or there is none.
func TestReviewCheckNothingToDo(t *testing.T) {
	cases := map[string]func(f *fakeGitHub){
		"check completed": func(f *fakeGitHub) {
			f.checks[reviewHead][0]["status"], f.checks[reviewHead][0]["conclusion"] = "completed", "success"
		},
		"head moved":      func(f *fakeGitHub) { f.head = otherHead },
		"closed":          func(f *fakeGitHub) { f.pullState = "closed" },
		"merged":          func(f *fakeGitHub) { f.pullState, f.merged = "closed", true },
		"no review check": func(f *fakeGitHub) { delete(f.checks, reviewHead) },
		"newer review's check": func(f *fakeGitHub) {
			f.checks[reviewHead] = append(f.checks[reviewHead], map[string]any{"id": orphanID + 1, "name": reviewCheckNm,
				"status": "in_progress", "started_at": reviewEnded.Add(time.Minute).Format(time.RFC3339)})
		},
		// The latest run of the name decides: a re-review completed it.
		"older run unfinished, latest completed": func(f *fakeGitHub) {
			f.checks[reviewHead] = append(f.checks[reviewHead], map[string]any{"id": orphanID + 1, "name": reviewCheckNm,
				"status": "completed", "conclusion": "success", "started_at": reviewEnded.Format(time.RFC3339)})
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := orphanedFake(t)
			change(f)
			e, _ := executor(f, reviewRuns())
			a := unfinishedAction()
			if applied, err := e.Recover(ctx, a); err != nil || !applied {
				t.Fatalf("Recover = %v, %v; want applied", applied, err)
			}
			if err := e.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if len(f.wrote()) != 0 {
				t.Errorf("writes %v, want none", f.wrote())
			}
		})
	}
}

// TestReviewCheckWithoutEnd: a run whose end is unknown completes the
// latest unfinished check whenever it started.
func TestReviewCheckWithoutEnd(t *testing.T) {
	f := orphanedFake(t)
	f.checks[reviewHead][0]["started_at"] = reviewEnded.Add(time.Hour).Format(time.RFC3339)
	e, _ := executor(f, reviewRuns())
	a := action.UnfinishedReview("sperano/vigie", 4, reviewCheckNm, reviewHead, reviewRunName, "")
	if err := e.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := []string{"comment", "complete 7"}; !slices.Equal(f.wrote(), want) {
		t.Fatalf("writes %v, want %v", f.wrote(), want)
	}
}

// TestReviewCheckMalformed: an action that does not parse is permanent.
func TestReviewCheckMalformed(t *testing.T) {
	f := orphanedFake(t)
	e, _ := executor(f, reviewRuns())
	good := unfinishedAction()
	noRun, badEnd, badSHA, noHead := good, good, good, good
	noRun.Detail = "@" + reviewEnded.Format(time.RFC3339)
	badEnd.Detail = reviewRunName + "@yesterday"
	badSHA.Value = reviewCheckNm + "@main"
	noHead.Value = reviewCheckNm
	for name, a := range map[string]action.Action{"no run": noRun, "bad end": badEnd, "bad sha": badSHA, "no head": noHead} {
		if err := e.Execute(ctx, a); !worker.IsPermanent(err) {
			t.Errorf("%s: %v, want permanent", name, err)
		}
	}
	if len(f.wrote()) != 0 {
		t.Errorf("writes %v, want none", f.wrote())
	}
}

// TestReviewCheckNoticeNeedsReviewer: a run without a reviewer cannot
// name its check: the notice is permanent and the check left as it is.
func TestReviewCheckNoticeNeedsReviewer(t *testing.T) {
	f := orphanedFake(t)
	r := reviewRuns()
	info := r[reviewRunName]
	info.Identity.Reviewer = ""
	r[reviewRunName] = info
	e, _ := executor(f, r)
	if err := e.Execute(ctx, unfinishedAction()); !worker.IsPermanent(err) {
		t.Fatalf("Execute = %v, want permanent", err)
	}
	if len(f.wrote()) != 0 {
		t.Errorf("writes %v, want none", f.wrote())
	}
}
