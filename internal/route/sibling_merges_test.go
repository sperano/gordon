package route_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// siblingHead is the head of sibling pull request 9.
const siblingHead = "89abcdef0123456789abcdef0123456789abcdef"

// trialKey is the trial-merge key of task 5's head with PR 9 at head.
func trialKey(head string) string {
	return "trial-merge:github/sperano/vigie/pull/4:" + readyHead + ":9@" + head
}

// updateKey is the update-branch key of task 5's head after PR 9 merged.
const updateKey = "update-branch:github/sperano/vigie/pull/4:" + readyHead + ":9"

// earlierWithHead is sibling 7 (index 1, ahead of task 5) whose open pull
// request 9 changes main.go at siblingHead.
func earlierWithHead() route.Sibling {
	pr := siblingPR(9, "main.go")
	pr.Head = siblingHead
	return route.Sibling{Task: 7, Index: 1, Status: route.StatusReview, PRs: []route.SiblingPR{pr}}
}

// TestTrialMergeDecidesTheHold pins the trial merge: an earlier
// overlapping sibling not tried yet holds the merge silently and queues
// the trial of both heads; a clean trial lifts the hold; a conflicting or
// failed one holds it with MERGE WHEN GREEN WAITS; a trial of an older
// sibling head is tried again.
func TestTrialMergeDecidesTheHold(t *testing.T) {
	cases := []struct {
		name               string
		trials             []route.TrialMerge
		merge, held, trial bool
	}{
		{name: "untried", trial: true},
		{name: "clean", trials: []route.TrialMerge{{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialClean}}, merge: true},
		{name: "conflict", trials: []route.TrialMerge{{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialConflict}}, held: true},
		{name: "failed", trials: []route.TrialMerge{{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialFailed}}, held: true},
		{name: "older sibling head", trials: []route.TrialMerge{{Sibling: 9, SiblingHead: readyHead, Result: route.TrialClean}},
			trial: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rd := mergeWanted(earlierWithHead())
			rd.Trials = c.trials
			got := keys(decideReady(t, rd, replay.Ledger{}).Actions)
			if slices.Contains(got, mergeKey) != c.merge || slices.Contains(got, heldNotice(7)) != c.held ||
				slices.Contains(got, trialKey(siblingHead)) != c.trial {
				t.Errorf("actions %v, want merge %v, held notice %v, trial %v", got, c.merge, c.held, c.trial)
			}
		})
	}
}

// TestHeldNoticeNamesTheEarliestUncleanSibling: with two earlier
// overlapping siblings, one merging cleanly and one not, the notice
// names the one that is not clean, and the clean one is not tried again.
func TestHeldNoticeNamesTheEarliestUncleanSibling(t *testing.T) {
	clean := earlierWithHead()
	clean.Index = 0
	other := siblingPR(11, "main.go")
	other.Head = readyHead
	unclean := route.Sibling{Task: 8, Index: 1, Status: route.StatusReview, PRs: []route.SiblingPR{other}}
	rd := mergeWanted(clean, unclean)
	rd.Trials = []route.TrialMerge{{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialClean},
		{Sibling: 11, SiblingHead: readyHead, Result: route.TrialConflict}}
	got := keys(decideReady(t, rd, replay.Ledger{}).Actions)
	if slices.Contains(got, mergeKey) || !slices.Contains(got, heldNotice(8)) || slices.Contains(got, heldNotice(7)) {
		t.Errorf("actions %v, want only the hold behind 8", got)
	}
	if slices.ContainsFunc(got, func(k string) bool { return strings.HasPrefix(k, "trial-merge:") }) {
		t.Errorf("actions %v: a recorded trial tried again", got)
	}
}

// TestHeldNoticeNamesTheEarliestOfTwoUncleanSiblings: with two earlier
// overlapping siblings whose trials both conflict, listed latest first,
// the notice names the earliest by index.
func TestHeldNoticeNamesTheEarliestOfTwoUncleanSiblings(t *testing.T) {
	first := earlierWithHead()
	first.Index = 0
	other := siblingPR(11, "main.go")
	other.Head = readyHead
	second := route.Sibling{Task: 8, Index: 1, Status: route.StatusReview, PRs: []route.SiblingPR{other}}
	rd := mergeWanted(second, first)
	rd.Trials = []route.TrialMerge{{Sibling: 11, SiblingHead: readyHead, Result: route.TrialConflict},
		{Sibling: 9, SiblingHead: siblingHead, Result: route.TrialConflict}}
	got := keys(decideReady(t, rd, replay.Ledger{}).Actions)
	if slices.Contains(got, mergeKey) || !slices.Contains(got, heldNotice(7)) || slices.Contains(got, heldNotice(8)) {
		t.Errorf("actions %v, want only the hold behind 7", got)
	}
}

// TestNoTrialWithoutMergeWhenGreen: a task not asking for merge when
// green tries nothing (the trial only decides Gordon's merge).
func TestNoTrialWithoutMergeWhenGreen(t *testing.T) {
	rd := readyState()
	rd.Parent = siblingParent
	self := route.Sibling{Task: 5, Index: 2, Status: route.StatusReview, PRs: []route.SiblingPR{siblingPR(4, "main.go")}}
	rd.Siblings = []route.Sibling{self, earlierWithHead()}
	got := keys(decideReady(t, rd, replay.Ledger{}).Actions)
	if slices.Contains(got, trialKey(siblingHead)) || slices.Contains(got, mergeKey) {
		t.Errorf("actions %v, want neither a trial nor a merge", got)
	}
}

// mergedSibling is sibling 7 whose pull request 9, changing files, merged.
func mergedSibling(files ...string) route.Sibling {
	return route.Sibling{Task: 7, Index: 1, Status: route.StatusDone,
		PRs: []route.SiblingPR{{Repository: repo, Number: 9, State: route.PRStateMerged, Files: files}}}
}

// TestMergedSiblingQueuesTheBranchUpdate pins the branch update: an
// overlapping sibling pull request that merged queues the update of the
// head once, and Gordon's merge waits for it; it is queued without merge
// when green too, and not for a sibling of other files or of another
// repository.
func TestMergedSiblingQueuesTheBranchUpdate(t *testing.T) {
	got := keys(decideReady(t, mergeWanted(mergedSibling("main.go")), replay.Ledger{}).Actions)
	if !slices.Contains(got, updateKey) || slices.Contains(got, mergeKey) {
		t.Errorf("actions %v, want the update and no merge", got)
	}
	rd := readyState()
	rd.Siblings = []route.Sibling{mergedSibling("main.go")}
	if got := keys(decideReady(t, rd, replay.Ledger{}).Actions); !slices.Contains(got, updateKey) {
		t.Errorf("actions %v without merge when green, want the update", got)
	}
	foreign := mergedSibling("main.go")
	foreign.PRs[0].Repository = "sperano/other"
	for name, sib := range map[string]route.Sibling{"other files": mergedSibling("x.go"), "other repository": foreign} {
		got := keys(decideReady(t, mergeWanted(sib), replay.Ledger{}).Actions)
		if slices.Contains(got, updateKey) || !slices.Contains(got, mergeKey) {
			t.Errorf("%s: actions %v, want the merge and no update", name, got)
		}
	}
}

// TestRecordedBranchUpdateLiftsTheHold pins what a recorded update does:
// GitHub's accepted update holds the merge on the head it updated from
// until its push lands (BranchUpdateLanding), then no longer; a head
// already current, a conflict (the conflict run's) or a refusal holds
// nothing; none queues the update again.
func TestRecordedBranchUpdateLiftsTheHold(t *testing.T) {
	recent, old := readAt.Add(-time.Minute), readAt.Add(-route.BranchUpdateLanding)
	cases := []struct {
		name  string
		up    route.BranchUpdate
		merge bool
	}{
		{"landing", route.BranchUpdate{Sibling: 9, From: readyHead, Result: route.UpdateUpdated, RecordedAt: recent}, false},
		{"never landed", route.BranchUpdate{Sibling: 9, From: readyHead, Result: route.UpdateUpdated, RecordedAt: old}, true},
		{"landed", route.BranchUpdate{Sibling: 9, From: siblingHead, Result: route.UpdateUpdated, RecordedAt: recent}, true},
		{"current", route.BranchUpdate{Sibling: 9, From: readyHead, Result: route.UpdateCurrent, RecordedAt: recent}, true},
		{"conflict", route.BranchUpdate{Sibling: 9, From: readyHead, Result: route.UpdateConflict, RecordedAt: recent}, true},
		{"refused", route.BranchUpdate{Sibling: 9, From: readyHead, Result: route.UpdateRefused, RecordedAt: recent}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rd := mergeWanted(mergedSibling("main.go"))
			rd.BranchUpdates = []route.BranchUpdate{c.up}
			got := keys(decideReady(t, rd, replay.Ledger{}).Actions)
			if slices.Contains(got, mergeKey) != c.merge || slices.Contains(got, updateKey) {
				t.Errorf("actions %v, want merge %v and no update", got, c.merge)
			}
		})
	}
}
