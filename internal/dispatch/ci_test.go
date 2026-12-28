package dispatch_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// ciCheck is the sample repository's CI check in ciRouting.
const ciCheck = "test"

// ciRunURL is the failed check run's page.
const ciRunURL = "https://github.com/sperano/gordon/actions/runs/900/job/901"

// ciRouting is the routing defaults with ciCheck the sample repository's
// one CI check.
func ciRouting() profile.Config {
	r := profiletest.Defaults()
	r.Policy.Readiness.CIChecks = map[string][]string{freshPR().Repository: {ciCheck}}
	return r
}

// ciFailed is the readiness backstop's delivery of the sample PR whose
// CI check failed while its reviewer passed, no Task on it.
func ciFailed() sample {
	pr := freshPR()
	yes := true
	pr.Mergeable = &yes
	done := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	rd := route.Readiness{PullRequest: pr, ReadAt: done.Add(time.Hour),
		CheckRuns: []event.CheckRun{
			{ID: 901, Name: ciCheck, Status: event.CheckRunCompleted, Conclusion: "failure", CompletedAt: done, URL: ciRunURL},
			{ID: 902, Name: "review/pr-challenger", Status: event.CheckRunCompleted, Conclusion: "success", CompletedAt: done},
		},
		Task: event.Task{ID: sampleGordonID, ProjectID: gordonID}, PRTask: linkedTask()}
	d := github("pull_request", map[string]any{"action": event.ActionReadiness, "sender": map[string]string{"login": "sperano"},
		"pull_request": map[string]any{"number": prNumber, "state": "open", "user": map[string]string{"login": pr.Author},
			"head": map[string]any{"ref": pr.HeadRef, "sha": headSHA}}})
	d.Headers[event.SyntheticHeader] = "reconcile"
	return sample{d, route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true}}
}

// TestCIFixMatchesGolden: a CI fix builds the pr-followup Task whose
// request is the head's failed check, from the readiness state.
func TestCIFixMatchesGolden(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	matchBuiltGoldenWith(t, b, "pr-followup-ci", ciFailed(), run.PRFollowUp, profile.ModeFollowUp)
}

// TestCIFixPromptQuotesTheFailedChecks: the prompt names the check, its
// conclusion, run id and page, and the checks page as the request.
func TestCIFixPromptQuotesTheFailedChecks(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	rn, _ := preparedBy(t, b, ciFailed(), run.PRFollowUp)
	prompt := rn.Task.Spec.Prompt
	for _, want := range []string{
		"Event: check_run\n",
		"Request: https://github.com/sperano/gordon/pull/7/checks\n",
		"- `test`: failure, check run 901, " + ciRunURL + "\n",
		"`gh run view --job <check run id> --log-failed -R sperano/gordon`",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if ann := rn.Task.Metadata.Annotations["task.spe.quebec/event"]; ann != "check_run" {
		t.Errorf("event annotation %q, want check_run", ann)
	}
}

// TestCIFixRefusedWithoutItsState: a CI fix whose readiness state lacks
// its head or linked task, or whose checks no longer fail, is refused
// rather than built with an empty request.
func TestCIFixRefusedWithoutItsState(t *testing.T) {
	b := dispatch.Builder{Routing: ciRouting(), Config: fixture(t)}
	s := ciFailed()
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
		{"check passed since", func(rd *route.Readiness) { rd.CheckRuns[0].Conclusion = "success" }},
	}
	want := dispatch.ReasonPrefix + dispatch.CodeUnknownCIFix
	for _, c := range cases {
		st := s.state
		rd := st.Readiness[0]
		rd.CheckRuns = append([]event.CheckRun(nil), rd.CheckRuns...)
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

func cloneDecision(t *testing.T, d route.Decision) route.Decision {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var out route.Decision
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
