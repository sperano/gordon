package route_test

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	ciFixName  = "grdn-5-vigie-followup-4-ci01234567"
	ciCapKey   = "post-notice:github/sperano/vigie/pull/4:ci-cap"
	ciDraftKey = "convert-to-draft:github/sperano/vigie/pull/4"
	ciRunURL   = "https://github.com/sperano/vigie/actions/runs/7/job/1"
)

// ciFailedState is readyState with its CI check failed and the PR's
// linked task read, as the worker reads it for a failed head.
func ciFailedState() route.Readiness {
	rd := readyState()
	rd.CheckRuns[0].Conclusion, rd.CheckRuns[0].URL = "failure", ciRunURL
	rd.PRTask = &route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "claude-opus"}
	return rd
}

// ciFamily decides rd with r and returns its pr-followup family, false
// when the decision has none.
func ciFamily(t *testing.T, r route.Router, rd route.Readiness, led replay.Ledger) (route.FamilyDecision, bool) {
	t.Helper()
	dec := r.DecideAuthenticated(readinessDelivery(t), route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true}, led)
	for _, fd := range dec.Families {
		if fd.Family == run.PRFollowUp {
			return fd, true
		}
	}
	return route.FamilyDecision{}, false
}

func TestCIFixStartsAFollowUpForTheFailedHead(t *testing.T) {
	fd, ok := ciFamily(t, router(), ciFailedState(), replay.Ledger{})
	if !ok {
		t.Fatal("no pr-followup family")
	}
	if fd.Outcome != route.Dispatch || fd.Project != "vigie" || len(fd.Runs) != 1 {
		t.Fatalf("%s/%q project %q with %d runs, want one dispatched run", fd.Outcome, fd.Reason, fd.Project, len(fd.Runs))
	}
	rn := fd.Runs[0]
	want := run.Identity{Family: run.PRFollowUp, Project: "vigie", Workspace: "vigie", Variant: "claude-opus", PR: 4,
		CommentKind: run.CIKind, HeadSHA: readyHead, HeadRef: "kelos/task-5", GordonTaskID: 5}
	if rn.Name != ciFixName || rn.Branch != "kelos/task-5" || rn.Identity != want {
		t.Errorf("run %q on %q, identity %+v", rn.Name, rn.Branch, rn.Identity)
	}
	submit := "submit-task:kelos/kelos-agents/" + ciFixName
	if !slices.Equal(keys(fd.Actions), []string{submit, ciDraftKey}) || fd.Actions[1].Detail != ciFixName {
		t.Errorf("actions %+v, want the submission and the draft for %s", fd.Actions, ciFixName)
	}
}

// TestCIFixRunsWithTheLinkedTasksAgent: the run takes the linked task's
// agent like any run on the pull request.
func TestCIFixRunsWithTheLinkedTasksAgent(t *testing.T) {
	rd := ciFailedState()
	rd.PRTask.Agent = "claude-sonnet"
	fd, _ := ciFamily(t, router(), rd, replay.Ledger{})
	if len(fd.Runs) != 1 || fd.Runs[0].Identity.Variant != "claude-sonnet" {
		t.Fatalf("runs %+v, want one claude-sonnet run", fd.Runs)
	}
}

func TestCIFixTimedOutCounts(t *testing.T) {
	rd := ciFailedState()
	rd.CheckRuns[0].Conclusion = "timed_out"
	if fd, _ := ciFamily(t, router(), rd, replay.Ledger{}); fd.Outcome != route.Dispatch {
		t.Errorf("%s/%q, want dispatch", fd.Outcome, fd.Reason)
	}
}

// TestCIFixNotDue: no CI fix family while the head's checks are not all
// in, or when what failed is no configured CI check.
func TestCIFixNotDue(t *testing.T) {
	cases := []struct {
		name   string
		change func(*route.Readiness)
	}{
		{"CI passed", func(rd *route.Readiness) { rd.CheckRuns[0].Conclusion = "success" }},
		{"CI cancelled", func(rd *route.Readiness) { rd.CheckRuns[0].Conclusion = "cancelled" }},
		{"a reviewer still runs", func(rd *route.Readiness) { rd.CheckRuns[2].Status, rd.CheckRuns[2].Conclusion = "in_progress", "" }},
		{"a reviewer's check missing", func(rd *route.Readiness) { rd.CheckRuns = rd.CheckRuns[:2] }},
		{"only a reviewer failed", func(rd *route.Readiness) {
			rd.CheckRuns[0].Conclusion, rd.CheckRuns[1].Conclusion = "success", "failure"
		}},
		{"an unconfigured check failed", func(rd *route.Readiness) {
			rd.CheckRuns[0].Conclusion = "success"
			rd.CheckRuns = append(rd.CheckRuns, check(9, "lint", "completed", "failure", readAt.Add(-time.Minute)))
		}},
		{"a rerun of the check passed", func(rd *route.Readiness) {
			rd.CheckRuns = append(rd.CheckRuns, check(9, "check", "completed", "success", readAt.Add(-time.Minute)))
		}},
		{"an announcement is active", func(rd *route.Readiness) {
			rd.Tasks = []route.KelosTask{{Name: "pr-open-x", Labels: map[string]string{roleLabel: "pr-open"},
				Annotations: map[string]string{repositoryKey: repo, prKey: "4"}}}
		}},
	}
	for _, c := range cases {
		rd := ciFailedState()
		c.change(&rd)
		if fd, ok := ciFamily(t, router(), rd, replay.Ledger{}); ok {
			t.Errorf("%s: pr-followup %s/%q, want none", c.name, fd.Outcome, fd.Reason)
		}
	}
}

func TestCIFixHeldOrRefused(t *testing.T) {
	finished := replay.Ledger{Runs: []route.RunRecord{{Name: ciFixName, Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}
	active := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-5-vigie-followup-4-rev9", Active: true,
		Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}
	cases := []struct {
		name    string
		change  func(*route.Readiness)
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"linked task unread", func(rd *route.Readiness) { rd.PRTask = nil }, replay.Ledger{}, route.Retry, route.ReasonStateUnavailable},
		{"linked task of another ref", func(rd *route.Readiness) { rd.PRTask.Ref = run.GordonRef(6) }, replay.Ledger{},
			route.Retry, route.ReasonStateUnavailable},
		{"the head's fix ran and ended", func(*route.Readiness) {}, finished, route.Duplicate, route.ReasonCIFixRan},
		{"a follow-up is active", func(*route.Readiness) {}, active, route.Ignore, route.ReasonTasksActive},
		{"a Task of the task runs", func(rd *route.Readiness) {
			rd.Tasks = []route.KelosTask{{Name: "grdn-5-vigie-impl-opus", Phase: "Running", Labels: map[string]string{taskLabel: "5"}}}
		}, replay.Ledger{}, route.Ignore, route.ReasonTasksActive},
	}
	for _, c := range cases {
		rd := ciFailedState()
		c.change(&rd)
		fd, ok := ciFamily(t, router(), rd, c.led)
		if !ok || fd.Outcome != c.outcome || fd.Reason != c.reason || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
			t.Errorf("%s: %s/%q runs %d actions %v, want %s/%q and nothing", c.name, fd.Outcome, fd.Reason,
				len(fd.Runs), keys(fd.Actions), c.outcome, c.reason)
		}
	}
}

// ciRun is a CI fix of PR 4's head sha8 in the ledger, finished.
func ciRun(sha8 string) route.RunRecord {
	return route.RunRecord{Name: "grdn-5-vigie-followup-4-ci" + sha8, Family: run.PRFollowUp, Workspace: "vigie", PR: 4}
}

func TestCIFixCountsAgainstTheRoundCap(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 2
	reviewed := func(rd *route.Readiness) {
		rd.Reviews = []event.Review{headReview(50, verdictBlocking, "aaaaaaaa", 2*time.Hour)}
		rd.Comments = []event.IssueComment{startNotice("pr-followup-vigie-4-r50")}
	}
	cases := []struct {
		name    string
		change  func(*route.Readiness)
		runs    []route.RunRecord
		outcome route.Outcome
		reason  string
	}{
		{"one earlier CI fix", func(*route.Readiness) {}, []route.RunRecord{ciRun("aaaaaaaa")}, route.Dispatch, ""},
		{"two earlier CI fixes", func(*route.Readiness) {}, []route.RunRecord{ciRun("aaaaaaaa"), ciRun("bbbbbbbb")},
			route.Act, route.ReasonCIRoundCap},
		{"a restart counts with its original", func(*route.Readiness) {},
			[]route.RunRecord{ciRun("aaaaaaaa"), ciRun("aaaaaaaa-retry1")}, route.Dispatch, ""},
		{"a CI fix of another PR", func(*route.Readiness) {}, []route.RunRecord{ciRun("aaaaaaaa"),
			{Name: "grdn-5-vigie-followup-5-cibbbbbbbb", Family: run.PRFollowUp, Workspace: "vigie", PR: 5}}, route.Dispatch, ""},
		{"a review round and a CI fix", reviewed, []route.RunRecord{ciRun("bbbbbbbb")}, route.Act, route.ReasonCIRoundCap},
		{"a review round alone", reviewed, nil, route.Dispatch, ""},
	}
	for _, c := range cases {
		rd := ciFailedState()
		c.change(&rd)
		fd, _ := ciFamily(t, r, rd, replay.Ledger{Runs: c.runs})
		if fd.Outcome != c.outcome || fd.Reason != c.reason {
			t.Errorf("%s: %s/%q, want %s/%q", c.name, fd.Outcome, fd.Reason, c.outcome, c.reason)
			continue
		}
		if c.outcome == route.Act && (!slices.Equal(keys(fd.Actions), []string{ciCapKey}) ||
			fd.Actions[0].Target != action.PullRequest(repo, 4) || len(fd.Runs) != 0) {
			t.Errorf("%s: actions %+v runs %d, want only the CI cap notice", c.name, fd.Actions, len(fd.Runs))
		}
	}
}

// TestCIFixWithTheCapOff: no cap configured, any number of earlier CI
// fixes leaves the head's own.
func TestCIFixWithTheCapOff(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 0
	led := replay.Ledger{Runs: []route.RunRecord{ciRun("aaaaaaaa"), ciRun("bbbbbbbb"), ciRun("cccccccc")}}
	if fd, _ := ciFamily(t, r, ciFailedState(), led); fd.Outcome != route.Dispatch {
		t.Errorf("%s/%q, want dispatch", fd.Outcome, fd.Reason)
	}
}

// TestCIRoundsLimitReviewFindings: CI fixes count in the readiness
// gate's shared cap, so a blocking review the cap left is round-limited.
func TestCIRoundsLimitReviewFindings(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 1
	rd := readyState()
	rd.Reviews = []event.Review{headReview(99, verdictBlocking, readyHead, time.Hour)}
	rd.CheckRuns[1].Conclusion = "failure"
	dec := r.DecideAuthenticated(readinessDelivery(t), route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true},
		replay.Ledger{Runs: []route.RunRecord{ciRun("aaaaaaaa")}})
	if fd := readinessFamily(t, dec); fd.Reason != route.ReasonRoundLimit {
		t.Errorf("%s/%q, want the round limit", fd.Outcome, fd.Reason)
	}
}

func TestCIFailedSortsTheFailedChecks(t *testing.T) {
	r := router()
	r.Config.Policy.Readiness.CIChecks[repo] = []string{"vet", "check", "build", "vet"}
	rd := ciFailedState()
	done := readAt.Add(-time.Minute)
	rd.CheckRuns = append(rd.CheckRuns, check(7, "vet", "completed", "timed_out", done),
		check(8, "build", "completed", "success", done))
	got := r.CIFailed(rd.PullRequest, rd.CheckRuns)
	if len(got) != 2 || got[0].Name != "check" || got[1].Name != "vet" {
		t.Errorf("failed %+v, want check then vet", got)
	}
}

func TestCIFixText(t *testing.T) {
	pr := event.PullRequest{Repository: repo, HeadSHA: readyHead}
	got := route.CIFixText(pr, []event.CheckRun{
		{ID: 1, Name: "check", Conclusion: "failure", URL: ciRunURL},
		{ID: 2, Name: "vet", Conclusion: "timed_out"},
	})
	want := "CI checks failed on head " + readyHead + " of this pull request:\n\n" +
		"- `check`: failure, check run 1, " + ciRunURL + "\n" +
		"- `vet`: timed_out, check run 2\n\n" +
		"Read each failed check's log (for a GitHub Actions job: `gh run view --job <check run id> --log-failed -R sperano/vigie`), " +
		"fix the cause on this branch, run the same check locally, and push. Fix a failure even when it is in a file " +
		"this pull request did not touch (a toolchain or base-branch change), and say so in your reply."
	if got != want {
		t.Errorf("text\n%q\nwant\n%q", got, want)
	}
}
