package store_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

const prRepo = "sperano/vigie"

// agentPR is task's pull request number n, open, changing files.
func agentPR(t *testing.T, dbURL string, task int64, n int, files ...string) event.PullRequest {
	t.Helper()
	return event.PullRequest{Repository: prRepo, Number: n, State: "open",
		HeadRef: run.GordonRef(gordonIDOf(t, dbURL, task)).Branch(), HeadSHA: "abc" + itoa(int64(n)), Files: files}
}

func itoa(n int64) string { return fmt.Sprintf("%02d", n) }

// readinessQueued are the inbox's synthetic readiness deliveries' keys.
func readinessQueued(t *testing.T, dbURL string) []string {
	t.Helper()
	var keys []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(delivery_key ORDER BY delivery_key), '{}') FROM inbox
		WHERE source = 'github'`, nil, &keys)
	return keys
}

// seedSiblings stores parent 10 with subtasks 11, 12 and 13, 12 blocked
// by 11.
func seedSiblings(t *testing.T, dbURL string) {
	t.Helper()
	seedSchedTask(t, dbURL, 10, "running", 0)
	seedSchedTask(t, dbURL, 11, "review", 10)
	seedSchedTask(t, dbURL, 12, "review", 10)
	seedSchedTask(t, dbURL, 13, "backlog", 10)
	storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id)
		SELECT c.id, 'blocked_by', b.id FROM tasks c, tasks b WHERE c.vikunja_id = 12 AND b.vikunja_id = 11`)
}

// TestRecordPullRequestKeepsFilesAndMerged pins the record: files only
// from a read with them, a non-agent branch not recorded, and a merged
// pull request never read back open by a stale read.
func TestRecordPullRequestKeepsFilesAndMerged(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	pr := agentPR(t, dbURL, 11, 4, "a.go", "b.go")
	if err := s.RecordPullRequest(ctx, pr, true); err != nil {
		t.Fatal(err)
	}
	pr.Files = nil
	if err := s.RecordPullRequest(ctx, pr, false); err != nil {
		t.Fatal(err)
	}
	other := pr
	other.HeadRef, other.Number = "renovate/x", 5
	if err := s.RecordPullRequest(ctx, other, true); err != nil {
		t.Fatal(err)
	}
	merged := pr
	merged.Merged, merged.State = true, "closed"
	for _, p := range []event.PullRequest{merged, pr} {
		if err := s.RecordPullRequest(ctx, p, false); err != nil {
			t.Fatal(err)
		}
	}
	sibs, err := s.Siblings(ctx, []int64{11})
	want := route.SiblingPR{Repository: prRepo, Number: 4, State: route.PRStateMerged, Files: []string{"a.go", "b.go"}}
	if err != nil || len(sibs) != 1 || len(sibs[0].PRs) != 1 || !slices.Equal(sibs[0].PRs[0].Files, want.Files) ||
		sibs[0].PRs[0].State != want.State {
		t.Fatalf("Siblings = %+v, %v, want only PR 4, merged, its files kept", sibs, err)
	}
}

// TestSiblingsReadsTheLedger pins what the gate gets: each sibling's row
// status, its blockers among the siblings and its pull requests.
func TestSiblingsReadsTheLedger(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	if err := s.RecordPullRequest(ctx, agentPR(t, dbURL, 12, 6, "a.go"), true); err != nil {
		t.Fatal(err)
	}
	sibs, err := s.Siblings(ctx, []int64{11, 12, 99})
	if err != nil || len(sibs) != 3 {
		t.Fatalf("Siblings = %+v, %v", sibs, err)
	}
	if sibs[0].Status != "review" || sibs[1].Task != 12 || !slices.Equal(sibs[1].BlockedBy, []int64{11}) ||
		len(sibs[1].PRs) != 1 || sibs[2].Status != "" {
		t.Errorf("siblings %+v", sibs)
	}
}

// TestClosingAPullRequestWakesItsSiblings pins the hold's lift: the read
// that finds a pull request merged (or closed) queues a readiness
// decision of each open sibling pull request once, however often it is
// read again; a sibling's closed one and another parent's are not
// queued.
func TestClosingAPullRequestWakesItsSiblings(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSiblings(t, dbURL)
	seedSchedTask(t, dbURL, 20, "running", 0)
	seedSchedTask(t, dbURL, 21, "review", 20)
	for _, p := range []event.PullRequest{agentPR(t, dbURL, 11, 4, "a.go"), agentPR(t, dbURL, 12, 6, "a.go"), agentPR(t, dbURL, 21, 8, "a.go")} {
		if err := s.RecordPullRequest(ctx, p, true); err != nil {
			t.Fatal(err)
		}
	}
	closed13 := agentPR(t, dbURL, 13, 7, "a.go")
	closed13.State = "closed"
	if err := s.RecordPullRequest(ctx, closed13, true); err != nil {
		t.Fatal(err)
	}
	// 13's pull request, first read closed, wakes the open 11 and 12.
	wakes := []string{"github/delivery/gordon-readiness/" + prRepo + "/4/abc04/after/" + prRepo + "/7",
		"github/delivery/gordon-readiness/" + prRepo + "/6/abc06/after/" + prRepo + "/7"}
	if got := readinessQueued(t, dbURL); !slices.Equal(got, wakes) {
		t.Fatalf("queued %v, want %v", got, wakes)
	}
	storetest.Exec(t, dbURL, `DELETE FROM inbox WHERE source = 'github'`)
	merged := agentPR(t, dbURL, 11, 4)
	merged.Merged, merged.State = true, "closed"
	for range 2 {
		if err := s.RecordPullRequest(ctx, merged, false); err != nil {
			t.Fatal(err)
		}
	}
	got := readinessQueued(t, dbURL)
	if len(got) != 1 || got[0] != "github/delivery/gordon-readiness/"+prRepo+"/6/abc06/after/"+prRepo+"/4" {
		t.Fatalf("queued %v, want PR 6's readiness once", got)
	}
	it := claimOne(t, s, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil || ev.Action != event.ActionReadiness || !ev.GitHub.Synthetic || ev.GitHub.PullRequest.Number != 6 {
		t.Fatalf("queued %+v, %v, want a synthetic readiness of PR 6", ev, err)
	}
}

// TestWebReadsPullRequestFiles: the web role reads the recorded files.
func TestWebReadsPullRequestFiles(t *testing.T) {
	owner, web, dbURL := webStore(t)
	seedSiblings(t, dbURL)
	if err := owner.RecordPullRequest(ctx, agentPR(t, dbURL, 11, 4, "a.go"), true); err != nil {
		t.Fatal(err)
	}
	got, err := web.OpenPullRequestFiles(ctx, []int64{11, 12})
	if err != nil || !slices.Equal(got[11], []string{"a.go"}) || len(got) != 1 {
		t.Fatalf("OpenPullRequestFiles = %v, %v", got, err)
	}
}
