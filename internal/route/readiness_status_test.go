package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// readyTaskID is readyState's Vikunja task.
const readyTaskID = 5

var (
	toReady  = &route.StatusChange{TaskID: readyTaskID, Status: route.StatusReadyToMerge, From: []string{route.StatusReview}}
	toReview = &route.StatusChange{TaskID: readyTaskID, Status: route.StatusReview, From: []string{route.StatusReadyToMerge}}
)

func decideReadyStatus(t *testing.T, r route.Router, rd route.Readiness) (string, *route.StatusChange) {
	t.Helper()
	dec := r.DecideAuthenticated(readinessDelivery(t), route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true},
		replay.Ledger{})
	return family(t, dec).Reason, dec.StatusChange
}

func expectStatus(t *testing.T, name string, got, want *route.StatusChange) {
	t.Helper()
	if (got == nil) != (want == nil) || got != nil && (got.TaskID != want.TaskID || got.Status != want.Status ||
		!slices.Equal(got.From, want.From) || got.Seed != nil || got.UnlessWaking) {
		t.Errorf("%s: status change %+v, want %+v", name, got, want)
	}
}

// TestReadinessStatusFollowsTheVerdict: the task goes from review to
// ready to merge when the ready-to-merge label goes on, and back on any
// other verdict.
func TestReadinessStatusFollowsTheVerdict(t *testing.T) {
	cases := []struct {
		name   string
		state  func() route.Readiness
		reason string
		want   *route.StatusChange
	}{
		{"ready head", readyState, route.ReasonReady, toReady},
		{"head not ready", func() route.Readiness {
			rd := readyState()
			rd.CheckRuns[0].Conclusion = "failure"
			return rd
		}, route.ReasonChecksUnacceptable, toReview},
		{"announced head still ready", announced, route.ReasonAlreadyAnnounced, toReady},
		{"announced head in conflict since", func() route.Readiness {
			rd, no := announced(), false
			rd.PullRequest.Mergeable = &no
			return rd
		}, route.ReasonAlreadyAnnounced, toReview},
		{"announced head a follow-up works on", func() route.Readiness {
			rd := announced()
			rd.Tasks = []route.KelosTask{{Name: "pr-followup-vigie-4-c1", Labels: map[string]string{route.RoleLabel: "pr-followup",
				route.PRLabel: "4"}, Annotations: map[string]string{route.RepositoryAnnotation: repo}}}
			return rd
		}, route.ReasonAlreadyAnnounced, toReview},
		{"announcement Task active", func() route.Readiness {
			rd := readyState()
			rd.Tasks = []route.KelosTask{{Name: "pr-open-vigie-4", Phase: "Running", Labels: map[string]string{
				route.RoleLabel: "pr-open", route.PRLabel: "4"}, Annotations: map[string]string{route.RepositoryAnnotation: repo}}}
			return rd
		}, route.ReasonAnnouncementActive, toReview},
		{"draft", func() route.Readiness {
			rd := readyState()
			rd.PullRequest.Draft = true
			return rd
		}, route.ReasonDraft, toReview},
		{"draft, task not read", func() route.Readiness {
			rd := readyState()
			rd.PullRequest.Draft = true
			rd.Task = event.Task{}
			return rd
		}, route.ReasonDraft, nil},
		{"draft of an author not allowed", func() route.Readiness {
			rd := readyState()
			rd.PullRequest.Draft, rd.PullRequest.Author = true, "mallory"
			return rd
		}, route.ReasonDraft, nil},
		{"task not read", func() route.Readiness {
			rd := readyState()
			rd.Task = event.Task{}
			return rd
		}, route.ReasonStateUnavailable, nil},
	}
	for _, c := range cases {
		reason, got := decideReadyStatus(t, router(), c.state())
		if reason != c.reason {
			t.Errorf("%s: reason %q, want %q", c.name, reason, c.reason)
		}
		expectStatus(t, c.name, got, c.want)
	}
}

func TestReadinessRoundLimitKeepsTheTaskInReview(t *testing.T) {
	rd, r := capped(verdictBlocking)
	reason, got := decideReadyStatus(t, *r, rd)
	if reason != route.ReasonRoundLimit {
		t.Errorf("reason %q, want %q", reason, route.ReasonRoundLimit)
	}
	expectStatus(t, "round limit", got, toReview)
}

// TestReadinessStatusWithoutVerdictLabels: the status follows the
// verdict even with no verdict label configured.
func TestReadinessStatusWithoutVerdictLabels(t *testing.T) {
	r := router()
	r.Config.Policy.ReadyToMergeLabel, r.Config.Policy.RoundLimitLabel = "", ""
	_, got := decideReadyStatus(t, r, readyState())
	expectStatus(t, "ready, no labels", got, toReady)
}

// TestReadinessStatusOfSeveralPullRequests: a decision changes the
// status of its one pull request that decides one, and none when
// several do.
func TestReadinessStatusOfSeveralPullRequests(t *testing.T) {
	moved := readyState()
	moved.PullRequest.Number, moved.PullRequest.HeadSHA = 6, "fedcba9876543210"
	st := route.State{Readiness: []route.Readiness{readyState(), moved}, ReadinessRead: true}
	dec := router().DecideAuthenticated(checkRunDelivery(t, "completed", repo), st, replay.Ledger{})
	expectStatus(t, "one ready, one moved", dec.StatusChange, toReady)
	other := readyState()
	other.PullRequest.Number, other.PullRequest.HeadRef, other.Task.ID, other.Task.GordonID = 6, "kelos/task-6", 6, 6
	st.Readiness[1] = other
	dec = router().DecideAuthenticated(checkRunDelivery(t, "completed", repo), st, replay.Ledger{})
	if len(dec.Families) != 2 || dec.StatusChange != nil {
		t.Errorf("two ready pull requests: %d families, status change %+v, want 2 and none", len(dec.Families), dec.StatusChange)
	}
}
