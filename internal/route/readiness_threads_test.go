package route_test

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	threadFixName = "grdn-5-vigie-followup-4-thr01234567"
	threadLink    = "https://github.com/sperano/vigie/pull/4#discussion_r9"
	// threadLogin is the review bot's login as GraphQL reports a
	// thread's author: without the [bot] suffix.
	threadLogin = "gordon-cole-ai"
)

// threadsState is readyState whose review bot approved the head while
// its thread stays unresolved, the PR's linked task read, as the worker
// reads it for such a head.
func threadsState() route.Readiness {
	rd := readyState()
	rd.Reviews = []event.Review{headReview(99, approve, readyHead, time.Hour)}
	rd.Threads = []event.ReviewThread{{Author: threadLogin, Body: "a bug", URL: threadLink}}
	rd.PRTask = &route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "claude-opus"}
	return rd
}

// threadRun is a thread fix of PR 4's head sha8 in the ledger, finished.
func threadRun(sha8 string) route.RunRecord {
	return route.RunRecord{Name: "grdn-5-vigie-followup-4-thr" + sha8, Family: run.PRFollowUp, Workspace: "vigie", PR: 4}
}

// decideThreads decides rd with r and led, and returns its readiness
// family and its pr-followup family, false when it has none.
func decideThreads(t *testing.T, r route.Router, rd route.Readiness, led replay.Ledger) (route.FamilyDecision, route.FamilyDecision, bool) {
	t.Helper()
	dec := r.DecideAuthenticated(readinessDelivery(t), route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true}, led)
	for _, fd := range dec.Families {
		if fd.Family == run.PRFollowUp {
			return readinessFamily(t, dec), fd, true
		}
	}
	return readinessFamily(t, dec), route.FamilyDecision{}, false
}

func TestThreadFixStartsAFollowUpForTheLeftThreads(t *testing.T) {
	ready, fd, ok := decideThreads(t, router(), threadsState(), replay.Ledger{})
	if ready.Reason != route.ReasonFollowUpPending {
		t.Errorf("readiness %s/%q, want the follow-up pending", ready.Outcome, ready.Reason)
	}
	if !ok || fd.Outcome != route.Dispatch || fd.Project != "vigie" || len(fd.Runs) != 1 {
		t.Fatalf("pr-followup %s/%q with %d runs, want one dispatched run", fd.Outcome, fd.Reason, len(fd.Runs))
	}
	rn := fd.Runs[0]
	want := run.Identity{Family: run.PRFollowUp, Project: "vigie", Workspace: "vigie", Variant: "claude-opus", PR: 4,
		CommentKind: run.ThreadKind, HeadSHA: readyHead, HeadRef: "kelos/task-5", GordonTaskID: 5}
	if rn.Name != threadFixName || rn.Branch != "kelos/task-5" || rn.Identity != want {
		t.Errorf("run %q on %q, identity %+v", rn.Name, rn.Branch, rn.Identity)
	}
	submit := "submit-task:kelos/kelos-agents/" + threadFixName
	if !slices.Equal(keys(fd.Actions), []string{submit, ciDraftKey}) || fd.Actions[1].Detail != threadFixName {
		t.Errorf("actions %+v, want the submission and the draft for %s", fd.Actions, threadFixName)
	}
}

// TestThreadFixAfterTheReviewsFollowUp is the case that left a pull
// request waiting: the suggestions review's follow-up ran and left its
// thread open, then a later review of the same bot approved.
func TestThreadFixAfterTheReviewsFollowUp(t *testing.T) {
	rd := threadsState()
	rd.FixSuggestions = true
	rd.Reviews = []event.Review{headReview(98, suggestions, "aaaaaaaa", 2*time.Hour), headReview(99, approve, readyHead, time.Hour)}
	rd.Threads[0].Body = "**Suggestion** pin the quips"
	led := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-5-vigie-followup-4-rev98", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}
	if _, fd, ok := decideThreads(t, router(), rd, led); !ok || fd.Outcome != route.Dispatch || len(fd.Runs) != 1 ||
		fd.Runs[0].Name != threadFixName {
		t.Errorf("pr-followup %v %s/%q runs %+v, want %s dispatched", ok, fd.Outcome, fd.Reason, fd.Runs, threadFixName)
	}
}

// TestThreadFixNotDue: no thread fix while something else holds the
// head, a review follow-up is due, or no counted thread is left.
func TestThreadFixNotDue(t *testing.T) {
	cases := []struct {
		name   string
		change func(*route.Readiness)
		reason string
	}{
		{"thread resolved", func(rd *route.Readiness) { rd.Threads[0].Resolved = true }, route.ReasonReady},
		{"foreign thread", func(rd *route.Readiness) { rd.Threads[0].Author = "mallory" }, route.ReasonReady},
		{"suggestion thread with the flag off", func(rd *route.Readiness) {
			rd.Threads[0].Body = "**Suggestion** rename"
		}, route.ReasonReady},
		{"the latest review has findings", func(rd *route.Readiness) { rd.Reviews[0].Body = verdictBlocking },
			route.ReasonFollowUpPending},
		{"an earlier review's follow-up is due", func(rd *route.Readiness) {
			rd.Reviews = append([]event.Review{headReview(98, verdictBlocking, readyHead, 2*time.Hour)}, rd.Reviews...)
		}, route.ReasonFollowUpPending},
		{"a follow-up is active", func(rd *route.Readiness) {
			rd.Tasks = []route.KelosTask{{Name: "grdn-5-vigie-followup-4-rev98", Phase: "Running",
				Labels: map[string]string{roleLabel: "pr-followup"}, Annotations: map[string]string{repositoryKey: repo, prKey: "4"}}}
		}, route.ReasonTasksActive},
		{"a reviewer still runs", func(rd *route.Readiness) {
			rd.CheckRuns[2].Status, rd.CheckRuns[2].Conclusion = "in_progress", ""
		}, route.ReasonChecksUnfinished},
		{"the head's thread fix Task exists", func(rd *route.Readiness) {
			rd.Tasks = []route.KelosTask{{Name: threadFixName + "-retry1", Phase: "Failed"}}
		}, route.ReasonReady},
	}
	for _, c := range cases {
		rd := threadsState()
		c.change(&rd)
		ready, fd, ok := decideThreads(t, router(), rd, replay.Ledger{})
		if ok {
			t.Errorf("%s: pr-followup %s/%q, want none", c.name, fd.Outcome, fd.Reason)
		}
		if ready.Reason != c.reason {
			t.Errorf("%s: readiness %s/%q, want %q", c.name, ready.Outcome, ready.Reason, c.reason)
		}
	}
}

// TestThreadFixOncePerHead: once the head's thread fix ran, its threads
// no longer hold the head; another head's fix leaves this head's own.
func TestThreadFixOncePerHead(t *testing.T) {
	ready, fd, ok := decideThreads(t, router(), threadsState(), replay.Ledger{Runs: []route.RunRecord{threadRun("01234567")}})
	if ok || ready.Reason != route.ReasonReady {
		t.Errorf("after the head's fix: pr-followup %v %s/%q, readiness %q; want none and ready", ok, fd.Outcome, fd.Reason, ready.Reason)
	}
	_, fd, ok = decideThreads(t, router(), threadsState(), replay.Ledger{Runs: []route.RunRecord{threadRun("aaaaaaaa")}})
	if !ok || fd.Outcome != route.Dispatch {
		t.Errorf("after another head's fix: pr-followup %v %s/%q, want dispatch", ok, fd.Outcome, fd.Reason)
	}
	// The head's fix releases its threads alone: a due review with
	// findings still holds the head, for its own follow-up.
	rd := threadsState()
	rd.Reviews[0].Body = verdictBlocking
	ready, fd, ok = decideThreads(t, router(), rd, replay.Ledger{Runs: []route.RunRecord{threadRun("01234567")}})
	if ok || ready.Reason != route.ReasonFollowUpPending {
		t.Errorf("findings after the head's fix: pr-followup %v %s/%q, readiness %q; want none and %q",
			ok, fd.Outcome, fd.Reason, ready.Reason, route.ReasonFollowUpPending)
	}
}

func TestThreadFixHeldWithoutTheLinkedTask(t *testing.T) {
	for name, change := range map[string]func(*route.Readiness){
		"linked task unread":         func(rd *route.Readiness) { rd.PRTask = nil },
		"linked task of another ref": func(rd *route.Readiness) { rd.PRTask.Ref = run.GordonRef(6) },
	} {
		rd := threadsState()
		change(&rd)
		_, fd, ok := decideThreads(t, router(), rd, replay.Ledger{})
		if !ok || fd.Outcome != route.Retry || fd.Reason != route.ReasonStateUnavailable || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
			t.Errorf("%s: pr-followup %v %s/%q, want retry/%q and nothing", name, ok, fd.Outcome, fd.Reason, route.ReasonStateUnavailable)
		}
	}
}

// TestThreadFixCountsAgainstTheRoundCap: at the cap the threads are left
// by the limit (the round-limit notice), and a thread fix is a round the
// CI fix's cap counts too.
func TestThreadFixCountsAgainstTheRoundCap(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 1
	ready, fd, ok := decideThreads(t, r, threadsState(), replay.Ledger{Runs: []route.RunRecord{threadRun("aaaaaaaa")}})
	if ok || ready.Reason != route.ReasonRoundLimit {
		t.Errorf("at the cap: pr-followup %v %s/%q, readiness %q; want none and the round limit", ok, fd.Outcome, fd.Reason, ready.Reason)
	}
	ci, _ := ciFamily(t, r, ciFailedState(), replay.Ledger{Runs: []route.RunRecord{threadRun("aaaaaaaa")}})
	if ci.Outcome != route.Act || ci.Reason != route.ReasonCIRoundCap {
		t.Errorf("CI fix after a thread fix: %s/%q, want act/%q", ci.Outcome, ci.Reason, route.ReasonCIRoundCap)
	}
}

// TestThreadFixLeavesACIFixFirst: a failed CI check is the head's fix;
// its threads wait for the next verdict.
func TestThreadFixLeavesACIFixFirst(t *testing.T) {
	rd := threadsState()
	rd.CheckRuns[0].Conclusion = "failure"
	_, fd, ok := decideThreads(t, router(), rd, replay.Ledger{})
	if !ok || len(fd.Runs) != 1 || fd.Runs[0].Identity.CommentKind != run.CIKind {
		t.Errorf("pr-followup %v runs %+v, want the CI fix alone", ok, fd.Runs)
	}
}

func TestUnresolvedBotThreads(t *testing.T) {
	rd := threadsState()
	rd.Threads = []event.ReviewThread{
		{Author: threadLogin, Body: "a bug", URL: "u1"},
		{Resolved: true, Author: threadLogin, Body: "fixed", URL: "u2"},
		{Author: "mallory", Body: "a bug", URL: "u3"},
		{Author: threadLogin, Body: "**Suggestion** rename", URL: "u4"},
		{Author: gordonBot, Body: "another", URL: "u5"},
	}
	urls := func(threads []event.ReviewThread) []string {
		var out []string
		for _, t := range threads {
			out = append(out, t.URL)
		}
		return out
	}
	if got := urls(router().UnresolvedBotThreads(&rd)); !slices.Equal(got, []string{"u1", "u5"}) {
		t.Errorf("flag off: %v, want u1 u5", got)
	}
	rd.FixSuggestions = true
	if got := urls(router().UnresolvedBotThreads(&rd)); !slices.Equal(got, []string{"u1", "u4", "u5"}) {
		t.Errorf("flag on: %v, want u1 u4 u5", got)
	}
}

func TestThreadFixText(t *testing.T) {
	pr := event.PullRequest{Repository: repo, HeadSHA: readyHead}
	got := route.ThreadFixText(pr, []event.ReviewThread{{URL: "u1", Body: "ignored"}, {URL: "u2"}})
	want := "Review-bot threads are still unresolved on head " + readyHead + " of this pull request, " +
		"and no review follow-up is due for them:\n\n- u1\n- u2\n\n" +
		"Assess each thread against the branch as it is now. Fix the valid findings and push; then reply in every " +
		"thread (the commit that fixes it, or why it is declined) and resolve it, as step 4 of the procedure says."
	if got != want {
		t.Errorf("text\n%q\nwant\n%q", got, want)
	}
}
