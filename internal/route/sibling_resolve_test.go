package route_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// resolving is a router that starts speculative resolutions.
func resolving() route.Router {
	r := router()
	r.SiblingResolve = true
	return r
}

// decideResolving is decideReady with speculative resolutions on.
func decideResolving(t *testing.T, rd route.Readiness) route.FamilyDecision {
	t.Helper()
	st := route.State{Readiness: []route.Readiness{rd}, ReadinessRead: true}
	return family(t, resolving().DecideAuthenticated(readinessDelivery(t), st, replay.Ledger{}))
}

// speculationKey is the key of a speculative resolution action of kind
// for task 5's pull request 4 at head against PR 9 at siblingHead.
func speculationKey(kind, head string) string {
	return kind + ":github/sperano/vigie/pull/4:" + head + ":9@" + siblingHead
}

// conflicting is mergeWanted behind sibling 7 in status, their trial
// merge recorded with result.
func conflicting(status, result string) route.Readiness {
	sib := earlierWithHead()
	sib.Status = status
	rd := mergeWanted(sib)
	rd.Trials = []route.TrialMerge{{Sibling: 9, SiblingHead: siblingHead, Result: result}}
	return rd
}

// TestSpeculateOnceTheEarlierIsReady pins the start: a trial conflicting
// with an earlier sibling ready to merge starts the speculative
// resolution of both heads (the merge still held); nothing starts for a
// sibling not ready yet, a failed trial, a resolution recorded for the
// pair, or without the Task template.
func TestSpeculateOnceTheEarlierIsReady(t *testing.T) {
	recorded := conflicting(route.StatusReadyToMerge, route.TrialConflict)
	recorded.Resolutions = []route.Resolution{{Head: readyHead, Sibling: 9, SiblingHead: siblingHead,
		Outcome: route.ResolveFailed}}
	cases := []struct {
		name string
		rd   route.Readiness
		on   bool
		want bool
	}{
		{"ready", conflicting(route.StatusReadyToMerge, route.TrialConflict), true, true},
		{"in review", conflicting(route.StatusReview, route.TrialConflict), true, false},
		{"trial failed", conflicting(route.StatusReadyToMerge, route.TrialFailed), true, false},
		{"recorded", recorded, true, false},
		{"no template", conflicting(route.StatusReadyToMerge, route.TrialConflict), false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := router()
			r.SiblingResolve = c.on
			st := route.State{Readiness: []route.Readiness{c.rd}, ReadinessRead: true}
			got := keys(family(t, r.DecideAuthenticated(readinessDelivery(t), st, replay.Ledger{})).Actions)
			if slices.Contains(got, speculationKey("sibling-resolve", readyHead)) != c.want ||
				slices.Contains(got, mergeKey) || !slices.Contains(got, heldNotice(7)) {
				t.Errorf("actions %v, want resolution %v and the merge held", got, c.want)
			}
		})
	}
}

// TestSpeculateOnlyTheEarliestConflict: two earlier siblings conflicting,
// only the earliest one (the one the notice names) is resolved.
func TestSpeculateOnlyTheEarliestConflict(t *testing.T) {
	first := earlierWithHead()
	first.Index, first.Status = 0, route.StatusReadyToMerge
	other := siblingPR(11, "main.go")
	other.Head = readyHead
	second := route.Sibling{Task: 8, Index: 1, Status: route.StatusReadyToMerge, PRs: []route.SiblingPR{other}}
	rd := mergeWanted(second, first)
	rd.Trials = []route.TrialMerge{{Sibling: 11, SiblingHead: readyHead, Result: route.TrialConflict},
		{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialConflict}}
	got := keys(decideResolving(t, rd).Actions)
	want := speculationKey("sibling-resolve", readyHead)
	n := len(slices.DeleteFunc(slices.Clone(got), func(k string) bool { return !strings.HasPrefix(k, "sibling-resolve:") }))
	if !slices.Contains(got, want) || n != 1 {
		t.Errorf("actions %v, want only %s", got, want)
	}
}

// TestSettleResolutions pins what an unsettled resolution needs: its
// replay once the sibling merged, its discard once a head moved, the
// sibling closed or left; nothing while the sibling is open at the
// resolved head or its head is unknown, nor for a settled one.
func TestSettleResolutions(t *testing.T) {
	open := func(head string) route.SiblingPR {
		pr := siblingPR(9, "main.go")
		pr.Head = head
		return pr
	}
	merged := siblingPR(9, "main.go")
	merged.State = route.PRStateMerged
	closed := siblingPR(9, "main.go")
	closed.State = route.PRStateClosed
	cases := []struct {
		name    string
		pr      *route.SiblingPR
		head    string
		outcome string
		want    string
	}{
		{"merged", &merged, readyHead, "", "sibling-replay"},
		{"closed", &closed, readyHead, "", "sibling-discard"},
		{"sibling moved", ptrPR(open(readyHead)), readyHead, "", "sibling-discard"},
		{"head moved", ptrPR(open(siblingHead)), "fedcba9876543210fedcba9876543210fedcba98", "", "sibling-discard"},
		{"sibling gone", nil, readyHead, "", "sibling-discard"},
		{"waiting", ptrPR(open(siblingHead)), readyHead, "", ""},
		{"sibling head unread", ptrPR(open("")), readyHead, "", ""},
		{"settled", &merged, readyHead, route.ResolveReplayed, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sib := route.Sibling{Task: 7, Index: 1, Status: route.StatusReadyToMerge}
			if c.pr != nil {
				sib.PRs = []route.SiblingPR{*c.pr}
			}
			rd := mergeWanted(sib)
			rd.Resolutions = []route.Resolution{{Head: c.head, Sibling: 9, SiblingHead: siblingHead, Outcome: c.outcome}}
			got := keys(decideResolving(t, rd).Actions)
			var found []string
			for _, kind := range []string{"sibling-replay", "sibling-discard"} {
				if slices.Contains(got, speculationKey(kind, c.head)) {
					found = append(found, kind)
				}
			}
			if want := []string{c.want}; c.want == "" && found != nil || c.want != "" && !slices.Equal(found, want) {
				t.Errorf("actions %v, want %q", got, c.want)
			}
		})
	}
}

func ptrPR(pr route.SiblingPR) *route.SiblingPR { return &pr }

// TestReplayInsteadOfBranchUpdate: once the sibling merged, a head whose
// resolution against it is unsettled is not branch-updated (its replay
// brings the merge in) and its merge waits; a settled one is updated.
func TestReplayInsteadOfBranchUpdate(t *testing.T) {
	for _, c := range []struct {
		outcome string
		update  bool
	}{{"", false}, {route.ResolveFailed, true}} {
		rd := mergeWanted(mergedSibling("main.go"))
		rd.Resolutions = []route.Resolution{{Head: readyHead, Sibling: 9, SiblingHead: siblingHead, Outcome: c.outcome}}
		got := keys(decideResolving(t, rd).Actions)
		if slices.Contains(got, updateKey) != c.update || slices.Contains(got, mergeKey) {
			t.Errorf("outcome %q: actions %v, want update %v and no merge", c.outcome, got, c.update)
		}
	}
}

// resolveEvent is the executor's delivery of the speculative resolution
// of vigie's PR 4 at head against PR 9 at siblingHead, synthetic unless
// webhook.
func resolveEvent(t *testing.T, webhook bool) event.Delivery {
	t.Helper()
	d := ghDelivery(t, "pull_request", map[string]any{"action": event.ActionSiblingResolve,
		"sender": map[string]any{"login": "sperano"},
		"gordon": map[string]any{"workspace": "", "sibling": 9, "sibling_head": siblingHead},
		"pull_request": map[string]any{"number": 4, "state": "open", "user": map[string]any{"login": "sperano"},
			"base": map[string]any{"ref": "main"}, "head": map[string]any{"ref": "kelos/vikunja-5", "sha": "abc12345"}}})
	if !webhook {
		d.Headers[event.SyntheticHeader] = "reconcile"
	}
	return d
}

// TestSiblingResolveDispatch pins the run: a pr-conflict run named
// resolve, on the side branch, resolving the head against the sibling's
// head, with the linked task's agent.
func TestSiblingResolveDispatch(t *testing.T) {
	dec := resolving().DecideAuthenticated(resolveEvent(t, false), conflictState(openPR(), "gpt-sol"), replay.Ledger{})
	fd := family(t, dec)
	expectFamily(t, fd, run.PRConflict, route.Dispatch, "")
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v", fd.Runs)
	}
	rn := fd.Runs[0]
	id := rn.Identity
	side := route.SideBranch(4, "abc12345", 9, siblingHead)
	if rn.Name != "grdn-7-vigie-resolve-4-89abcdef-abc12345" || rn.Branch != side || id.HeadRef != "kelos/vikunja-5" ||
		id.HeadSHA != "abc12345" || id.Sibling != 9 || id.SiblingHead != siblingHead || id.SideBranch != side ||
		id.Variant != "gpt-sol" || rn.Profile.Mode != "followup" {
		t.Errorf("run %+v identity %+v", rn, id)
	}
	if side != "gordon-resolve-4-abc12345-9-89abcdef" {
		t.Errorf("side branch %q", side)
	}
}

// TestSiblingResolveRefusals: no run without the Task template, for a
// webhook, before the pull request is read, or once it moved, closed,
// became a draft, was opened by another author or comes from another
// repository.
func TestSiblingResolveRefusals(t *testing.T) {
	moved, closed, draft, other, foreign := openPR(), openPR(), openPR(), openPR(), openPR()
	moved.HeadSHA, closed.State, draft.Draft, other.Author = "def67890", "closed", true, "mallory"
	foreign.HeadRepo = "mallory/vigie"
	cases := []struct {
		name    string
		r       route.Router
		d       event.Delivery
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		{"off", router(), resolveEvent(t, false), conflictState(openPR(), ""), route.Ignore, route.ReasonSiblingResolveOff},
		{"webhook", resolving(), resolveEvent(t, true), conflictState(openPR(), ""), route.Ignore, route.ReasonActionNotRouted},
		{"unread", resolving(), resolveEvent(t, false), route.State{}, route.Retry, route.ReasonStateUnavailable},
		{"moved", resolving(), resolveEvent(t, false), conflictState(moved, ""), route.Stale, route.ReasonHeadMoved},
		{"closed", resolving(), resolveEvent(t, false), conflictState(closed, ""), route.Stale, route.ReasonPullRequestClosed},
		{"draft", resolving(), resolveEvent(t, false), conflictState(draft, ""), route.Stale, route.ReasonDraft},
		{"author", resolving(), resolveEvent(t, false), conflictState(other, ""), route.Reject, route.ReasonAuthorNotAllowed},
		{"foreign", resolving(), resolveEvent(t, false), conflictState(foreign, ""), route.Ignore, route.ReasonForeignHead},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dec := c.r.DecideAuthenticated(c.d, c.st, replay.Ledger{})
			got, reason := dec.Outcome, dec.Reason
			if len(dec.Families) == 1 {
				got, reason = dec.Families[0].Outcome, dec.Families[0].Reason
				if len(dec.Families[0].Runs) != 0 {
					t.Errorf("runs %+v", dec.Families[0].Runs)
				}
			}
			if got != c.outcome || reason != c.reason {
				t.Errorf("decision %s/%q, want %s/%q", got, reason, c.outcome, c.reason)
			}
		})
	}
}

// TestSiblingResolveReads: a synthetic resolution reads its pull request
// and linked task; a webhook reads nothing.
func TestSiblingResolveReads(t *testing.T) {
	for _, webhook := range []bool{false, true} {
		ev, err := event.Parse(resolveEvent(t, webhook))
		if err != nil {
			t.Fatal(err)
		}
		got := router().Reads(ev)
		if got.PullRequest == webhook || (got.LinkedTask == "vigie") == webhook {
			t.Errorf("webhook %v: reads %+v", webhook, got)
		}
	}
}
