package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// siblingParent is the parent of task 5 (readyState's) and its siblings.
const siblingParent = 1

// overlapNotice is the parent's pr-overlap notice key of a pair.
func overlapNotice(earlier, later int64) string {
	return "post-notice:vikunja/task/1:pr-overlap:" + notice.Pair{Earlier: earlier, Later: later}.Detail()
}

// heldNotice is task 5's merge-held notice key, waiting for earlier.
func heldNotice(earlier int64) string {
	return "post-notice:" + readyTask + ":merge-held:" + notice.Held{SHA: readyHead, Earlier: earlier}.Detail()
}

// siblingPR is a sibling's open pull request of the test repository.
func siblingPR(number int, files ...string) route.SiblingPR {
	return route.SiblingPR{Repository: repo, Number: number, State: route.PRStateOpen, Files: files}
}

// mergeWanted is readyState with merge when green asked by the owner,
// task 5 at index 2 under the parent, with sibs.
func mergeWanted(sibs ...route.Sibling) route.Readiness {
	rd := readyState()
	rd.Task.Labels = append(rd.Task.Labels, "auto-merge")
	rd.Task.LabelCreators = map[string][]string{"auto-merge": {"eric"}}
	rd.Parent = siblingParent
	self := route.Sibling{Task: 5, Index: 2, Status: route.StatusReview, PRs: []route.SiblingPR{siblingPR(4, "main.go")}}
	rd.Siblings = append([]route.Sibling{self}, sibs...)
	return rd
}

// TestEarlierOverlappingSiblingHoldsMergeWhenGreen pins the hold: an
// earlier sibling (by index) whose open pull request changes the same
// file holds Gordon's merge, the task says why once per head, the
// parent's pair notice names the earlier first, and the ready verdict,
// labels and notice still go out (a hand merge is never held).
func TestEarlierOverlappingSiblingHoldsMergeWhenGreen(t *testing.T) {
	earlier := route.Sibling{Task: 7, Index: 1, Status: route.StatusReview, PRs: []route.SiblingPR{siblingPR(9, "main.go", "x.go")}}
	fd := decideReady(t, mergeWanted(earlier), replay.Ledger{})
	got := keys(fd.Actions)
	if slices.Contains(got, mergeKey) {
		t.Fatalf("actions %v: merged past the earlier sibling", got)
	}
	for _, want := range []string{overlapNotice(7, 5), heldNotice(7), readyNotice, readyLabel} {
		if !slices.Contains(got, want) {
			t.Errorf("actions %v, want %s", got, want)
		}
	}
	if fd.Reason != route.ReasonReady {
		t.Errorf("reason %q, want the head still ready", fd.Reason)
	}
}

// TestHoldLiftsWhenTheEarlierSiblingIsDone pins no deadlock: the hold
// goes once the earlier sibling's pull request is merged (of other files:
// an overlapping one waits for the branch update, sibling_merges_test) or
// closed unmerged, or its task is done, cancelled (back in the backlog) or
// closed; and a later sibling or one changing other files holds nothing.
func TestHoldLiftsWhenTheEarlierSiblingIsDone(t *testing.T) {
	prOf := func(state string, files ...string) []route.SiblingPR {
		return []route.SiblingPR{{Repository: repo, Number: 9, State: state, Files: files}}
	}
	cases := map[string]route.Sibling{
		"merged":          {Task: 7, Index: 1, Status: route.StatusDone, PRs: prOf(route.PRStateMerged, "other.go")},
		"closed":          {Task: 7, Index: 1, Status: route.StatusWaitingOnYou, PRs: prOf(route.PRStateClosed, "main.go")},
		"task done":       {Task: 7, Index: 1, Done: true, PRs: prOf(route.PRStateOpen, "main.go")},
		"cancelled":       {Task: 7, Index: 1, Status: route.StatusBacklog, PRs: prOf(route.PRStateOpen, "main.go")},
		"won't do":        {Task: 7, Index: 1, Status: route.StatusWontDo, PRs: prOf(route.PRStateOpen, "main.go")},
		"later sibling":   {Task: 7, Index: 3, Status: route.StatusReview, PRs: prOf(route.PRStateOpen, "main.go")},
		"other files":     {Task: 7, Index: 1, Status: route.StatusReview, PRs: prOf(route.PRStateOpen, "other.go")},
		"no pull request": {Task: 7, Index: 1, Status: route.StatusRunning},
	}
	for name, sib := range cases {
		t.Run(name, func(t *testing.T) {
			fd := decideReady(t, mergeWanted(sib), replay.Ledger{})
			if got := keys(fd.Actions); !slices.Contains(got, mergeKey) || slices.Contains(got, heldNotice(7)) {
				t.Errorf("actions %v, want the merge and no hold", got)
			}
		})
	}
}

// TestBlockedByOrdersBeforeIndex pins the merge order: a blocked-by edge
// among the siblings comes first, so a sibling with a higher index that
// blocks the task holds it, and the task blocked by none of a lower
// index does not hold the one blocking it.
func TestBlockedByOrdersBeforeIndex(t *testing.T) {
	blocker := route.Sibling{Task: 7, Index: 3, Status: route.StatusReview, PRs: []route.SiblingPR{siblingPR(9, "main.go")}}
	rd := mergeWanted(blocker)
	rd.Siblings[0].BlockedBy = []int64{7}
	fd := decideReady(t, rd, replay.Ledger{})
	if got := keys(fd.Actions); slices.Contains(got, mergeKey) || !slices.Contains(got, overlapNotice(7, 5)) {
		t.Errorf("actions %v, want 5 held by its blocker 7", got)
	}
}

// TestSiblingOrderIsTotal pins that a cycle cannot deadlock: siblings
// blocking each other are ordered by index then id, each exactly once,
// so exactly one of two overlapping siblings holds the other.
func TestSiblingOrderIsTotal(t *testing.T) {
	sibs := []route.Sibling{{Task: 9, Index: 2, BlockedBy: []int64{8}}, {Task: 8, Index: 2, BlockedBy: []int64{9}},
		{Task: 3, Index: 5, BlockedBy: []int64{9}}, {Task: 4, Index: 1}}
	if got := route.SiblingOrder(sibs); !slices.Equal(got, []int64{4, 8, 9, 3}) {
		t.Fatalf("order %v, want [4 8 9 3]", got)
	}
	a := route.Sibling{Task: 7, Index: 1, Status: route.StatusReview, BlockedBy: []int64{5}, PRs: []route.SiblingPR{siblingPR(9, "main.go")}}
	rd := mergeWanted(a)
	rd.Siblings[0].BlockedBy = []int64{7}
	fd := decideReady(t, rd, replay.Ledger{})
	if got := keys(fd.Actions); slices.Contains(got, mergeKey) {
		t.Errorf("actions %v: 5 (index 2) merged before 7 (index 1) on a cycle", got)
	}
}

// TestOverlapNoticeIsOnePerPair: the same pair decided again, from
// either pull request, queues the same notice key, which the outbox
// posts once.
func TestOverlapNoticeIsOnePerPair(t *testing.T) {
	later := route.Sibling{Task: 7, Index: 3, Status: route.StatusReview, PRs: []route.SiblingPR{siblingPR(9, "main.go")}}
	for range 2 {
		fd := decideReady(t, mergeWanted(later), replay.Ledger{})
		if got := keys(fd.Actions); !slices.Contains(got, overlapNotice(5, 7)) {
			t.Fatalf("actions %v, want the pair notice 5-7", got)
		}
	}
	rd := mergeWanted(later)
	rd.Parent = 0
	fd := decideReady(t, rd, replay.Ledger{})
	if got := keys(fd.Actions); slices.ContainsFunc(got, func(k string) bool { return k == overlapNotice(5, 7) }) {
		t.Errorf("actions %v: a pair notice without a parent", got)
	}
}
