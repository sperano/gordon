package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// trialPR is pull request 4's head on its agent branch.
var trialPR = event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: "head4", HeadRef: "kelos/task-11"}

// TestRecordTrialMergeOncePerPairOfHeads pins the trial record: kept once
// per pair of heads (a second record changes nothing), read by the head,
// and each new pair queues one readiness decision of the head.
func TestRecordTrialMergeOncePerPairOfHeads(t *testing.T) {
	s, dbURL := storetest.Open(t)
	rec := store.TrialMergeRecord{PR: trialPR, Sibling: 9, SiblingHead: "sib1", Result: route.TrialClean}
	again := rec
	again.Result = route.TrialConflict
	other := rec
	other.SiblingHead = "sib2"
	other.Result = route.TrialConflict
	for _, r := range []store.TrialMergeRecord{rec, again, other} {
		if err := s.RecordTrialMerge(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.TrialMerges(ctx, prRepo, 4, "head4")
	want := []route.TrialMerge{{Sibling: 9, SiblingHead: "sib1", Result: route.TrialClean},
		{Sibling: 9, SiblingHead: "sib2", Result: route.TrialConflict}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("TrialMerges = %+v, %v; want %+v", got, err, want)
	}
	if other, err := s.TrialMerges(ctx, prRepo, 4, "head5"); err != nil || len(other) != 0 {
		t.Errorf("another head's trials %+v, %v", other, err)
	}
	for sib, want := range map[string]bool{"sib1": true, "sib3": false} {
		if ok, err := s.TrialMerged(ctx, prRepo, 4, "head4", 9, sib); err != nil || ok != want {
			t.Errorf("TrialMerged(%s) = %v, %v; want %v", sib, ok, err, want)
		}
	}
	wantKeys := []string{"github/delivery/gordon-readiness/sperano/vigie/4/head4/trial/9/sib1",
		"github/delivery/gordon-readiness/sperano/vigie/4/head4/trial/9/sib2"}
	if keys := readinessQueued(t, dbURL); !slices.Equal(keys, wantKeys) {
		t.Errorf("queued %v, want %v", keys, wantKeys)
	}
}

// TestRecordBranchUpdateOncePerSibling pins the update record: kept once
// per pull request and merged sibling, with the head it updated from,
// and each new one queues one readiness decision of that head.
func TestRecordBranchUpdateOncePerSibling(t *testing.T) {
	s, dbURL := storetest.Open(t)
	first := store.BranchUpdateRecord{PR: trialPR, Sibling: 9, Result: route.UpdateUpdated}
	again := first
	again.PR.HeadSHA, again.Result = "head5", route.UpdateCurrent
	other := first
	other.Sibling, other.Result = 10, route.UpdateConflict
	for _, r := range []store.BranchUpdateRecord{first, again, other} {
		if err := s.RecordBranchUpdate(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.BranchUpdates(ctx, prRepo, 4)
	if err != nil || len(got) != 2 || got[0].Sibling != 9 || got[0].From != "head4" || got[0].Result != route.UpdateUpdated ||
		got[1].Sibling != 10 || got[1].Result != route.UpdateConflict || got[0].RecordedAt.IsZero() {
		t.Errorf("BranchUpdates = %+v, %v", got, err)
	}
	wantKeys := []string{"github/delivery/gordon-readiness/sperano/vigie/4/head4/update/10",
		"github/delivery/gordon-readiness/sperano/vigie/4/head4/update/9"}
	if keys := readinessQueued(t, dbURL); !slices.Equal(keys, wantKeys) {
		t.Errorf("queued %v, want %v", keys, wantKeys)
	}
}

// TestSiblingsReadTheRecordedHead: a sibling's pull request carries the
// head Gordon last recorded.
func TestSiblingsReadTheRecordedHead(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	if err := s.RecordPullRequest(ctx, agentPR(t, dbURL, 11, 4, "a.go"), true); err != nil {
		t.Fatal(err)
	}
	sibs, err := s.Siblings(ctx, []int64{11})
	if err != nil || len(sibs) != 1 || len(sibs[0].PRs) != 1 || sibs[0].PRs[0].Head != "abc04" {
		t.Fatalf("Siblings = %+v, %v; want PR 4 at abc04", sibs, err)
	}
}
