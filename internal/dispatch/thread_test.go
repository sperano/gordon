package dispatch_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// threadURL is the review bot's unresolved thread on the sample PR.
const threadURL = "https://github.com/sperano/gordon/pull/7#discussion_r903"

// threadsLeft is the readiness backstop's delivery of the sample PR
// whose checks passed and whose review bot approved, one of its threads
// still unresolved, no Task on it.
func threadsLeft() sample {
	s := ciFailed()
	rd := &s.state.Readiness[0]
	rd.CheckRuns[0].Conclusion = "success"
	rd.Reviews = []event.Review{{ID: 904, Author: "gordon-cole-ai[bot]", Body: "**Review verdict: approve**",
		CommitID: headSHA, SubmittedAt: time.Date(2026, 12, 28, 3, 59, 0, 0, time.UTC)}}
	rd.Threads = []event.ReviewThread{
		{Author: "gordon-cole-ai", Body: "**Blocking** a bug", URL: threadURL},
		{Resolved: true, Author: "gordon-cole-ai", Body: "**Blocking** fixed", URL: threadURL + "0"},
	}
	return s
}

// TestThreadFixMatchesGolden: a thread fix builds the pr-followup Task
// whose request is the head's unresolved review-bot threads, from the
// readiness state.
func TestThreadFixMatchesGolden(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	matchBuiltGoldenWith(t, b, "pr-followup-threads", threadsLeft(), run.PRFollowUp, profile.ModeFollowUp)
}

// TestThreadFixPromptListsTheUnresolvedThreads: the prompt names the
// thread event, the files page as the request and only the unresolved
// thread's link.
func TestThreadFixPromptListsTheUnresolvedThreads(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	rn, _ := preparedBy(t, b, threadsLeft(), run.PRFollowUp)
	prompt := rn.Task.Spec.Prompt
	for _, want := range []string{
		"Event: pull_request_review_thread\n",
		"Request: https://github.com/sperano/gordon/pull/7/files\n",
		"\n- " + threadURL + "\n\n",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, threadURL+"0") {
		t.Errorf("prompt lists the resolved thread:\n%s", prompt)
	}
	if ann := rn.Task.Metadata.Annotations["task.spe.quebec/event"]; ann != "pull_request_review_thread" {
		t.Errorf("event annotation %q, want pull_request_review_thread", ann)
	}
}

// TestThreadFixRefusedWithoutItsState: a thread fix whose readiness
// state lacks its head or linked task, or whose threads were resolved
// since, is refused rather than built with an empty request.
func TestThreadFixRefusedWithoutItsState(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	s := threadsLeft()
	dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*route.Readiness)
	}{
		{"head moved", func(rd *route.Readiness) { rd.PullRequest.HeadSHA = strings.Repeat("f", len(headSHA)) }},
		{"linked task unread", func(rd *route.Readiness) { rd.PRTask = nil }},
		{"thread resolved since", func(rd *route.Readiness) { rd.Threads[0].Resolved = true }},
	}
	want := dispatch.ReasonPrefix + dispatch.CodeUnknownThreadFix
	for _, c := range cases {
		st := s.state
		rd := st.Readiness[0]
		rd.Threads = append([]event.ReviewThread(nil), rd.Threads...)
		c.change(&rd)
		st.Readiness = []route.Readiness{rd}
		d := cloneDecision(t, dec)
		p := dispatch.Preparer{Builder: b, Transcripts: &fakeTranscripts{t: sampleTranscript()}}
		p.Prepare(context.Background(), inboxID, ev, st, &d)
		fd := familyOf(t, d, run.PRFollowUp)
		if fd.Outcome != route.Reject || fd.Reason != want || len(fd.Runs) != 0 {
			t.Errorf("%s: %s/%q with %d runs, want reject/%q", c.name, fd.Outcome, fd.Reason, len(fd.Runs), want)
		}
	}
}
