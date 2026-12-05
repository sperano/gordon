package ghlife

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/upstream"
)

// runInterval keeps Run's periodic pass from firing during a test: only
// its first pass, at start, runs.
const runInterval = 24 * time.Hour

// kickedRun runs c.Run with a controlled After: each wait Run asks for is
// sent on the returned channel, and fires when the test sends on it.
// stop cancels Run and fails the test if Run asks for another wait
// before it returns.
func kickedRun(t *testing.T, c *ConflictReconciler) (waits <-chan chan time.Time, stop func()) {
	t.Helper()
	asked := make(chan chan time.Time)
	c.After = func(d time.Duration) <-chan time.Time {
		if d != ConflictKickDelay {
			t.Errorf("waited %v, want %v", d, ConflictKickDelay)
		}
		ch := make(chan time.Time)
		asked <- ch
		return ch
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, runInterval)
	}()
	return asked, func() {
		cancel()
		select {
		case <-asked:
			t.Fatal("another kicked scan was scheduled")
		case <-done:
		}
	}
}

func fire(t *testing.T, waits <-chan chan time.Time) {
	t.Helper()
	(<-waits) <- time.Time{}
}

func clean(pr event.PullRequest) event.PullRequest {
	yes := true
	pr.Mergeable, pr.MergeableState = &yes, "clean"
	return pr
}

func countReads(g *conflictGitHub, key string) int {
	n := 0
	for _, r := range g.reads {
		if r == key {
			n++
		}
	}
	return n
}

// TestConflictKickOnlyForAWorkspaceRef: a push kicks a scan of its
// repository only when the branch is one of its Workspaces' refs.
func TestConflictKickOnlyForAWorkspaceRef(t *testing.T) {
	c := conflictReconciler(&conflictGitHub{}, &conflictInbox{}, "vigie", "cocovm", "cocovm-3d")
	c.Kick(vigie, "main")
	c.Kick(cocovm, "feature/3d")
	c.Kick(cocovm, "main")
	c.Kick(vigie, "feature/3d")
	c.Kick(vigie, "kelos/vikunja-5")
	c.Kick("sperano/unconfigured", "main")
	var got []string
	for len(c.kickChan()) > 0 {
		got = append(got, <-c.kickChan())
	}
	if want := []string{vigie, cocovm, cocovm}; !slices.Equal(got, want) {
		t.Fatalf("kicked %v, want %v", got, want)
	}
}

// TestConflictKickDropsBeyondTheBuffer: a kick never blocks; one the
// buffer cannot hold is dropped and logged.
func TestConflictKickDropsBeyondTheBuffer(t *testing.T) {
	logs := &bytes.Buffer{}
	c := conflictReconciler(&conflictGitHub{}, &conflictInbox{}, "vigie")
	c.Log = logging.New(logs, slog.LevelDebug)
	for range conflictKickBuffer + 1 {
		c.Kick(vigie, "main")
	}
	if n := len(c.kickChan()); n != conflictKickBuffer {
		t.Fatalf("%d kicks waiting, want %d", n, conflictKickBuffer)
	}
	if n := strings.Count(logs.String(), "conflict scan kick dropped"); n != 1 {
		t.Fatalf("%d drops logged, want 1: %s", n, logs.String())
	}
}

// TestConflictRunScansAKickedRepositoryUntilMergeabilityIsKnown: Run
// passes over every Workspace at start; a kicked repository is then
// scanned alone, after the delay, again while GitHub has not computed a
// candidate's mergeability, and its conflict is queued as soon as GitHub
// reports it. Two kicks before the scan share it.
func TestConflictRunScansAKickedRepositoryUntilMergeabilityIsKnown(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol")
	other := conflictPR(cocovm, 7, "kelos/vikunja-8", "main", "kelos:gpt-sol")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr), cocovm: openListing(other)},
		seq:   map[string][]event.PullRequest{prKey(vigie, 4): {pr, pr, dirty(pr)}},
		fresh: map[string]event.PullRequest{prKey(cocovm, 7): clean(other)}}
	s := &conflictInbox{}
	c := conflictReconciler(g, s, "vigie", "cocovm")
	c.Kick(vigie, "main")
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c)
	fire(t, waits) // mergeability still unknown: scanned again
	fire(t, waits) // in conflict: queued, no further scan
	stop()
	if n := countReads(g, prKey(vigie, 4)); n != 3 {
		t.Fatalf("%d reads of the kicked PR, want 3 (start, two kicked scans): %v", n, g.reads)
	}
	if n := countReads(g, prKey(cocovm, 7)); n != 1 {
		t.Fatalf("%d reads of the other repository's PR, want 1 (start only): %v", n, g.reads)
	}
	if len(s.queued) != 1 || s.queued[0].Scope != "github/"+vigie {
		t.Fatalf("queued %+v, want the kicked repository's conflict", s.queued)
	}
	if v := testutil.ToFloat64(c.Metrics.ConflictReconcileQueued); v != 1 {
		t.Fatalf("queued metric = %v, want 1", v)
	}
}

// TestConflictRunStopsAKickedScanAfterItsBudget: a kicked repository
// whose scan keeps failing or keeps finding unknown mergeability is
// scanned ConflictKickScans times, then left to the periodic pass.
func TestConflictRunStopsAKickedScanAfterItsBudget(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol")
	cases := []struct {
		name   string
		g      *conflictGitHub
		result string
	}{
		{"mergeability never computed", &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
			fresh: map[string]event.PullRequest{prKey(vigie, 4): pr}}, lifecycle.ReconcileOK},
		{"listing fails", &conflictGitHub{listErr: map[string]error{vigie: errors.New("down")}}, lifecycle.ReconcileError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := conflictReconciler(tc.g, &conflictInbox{}, "vigie")
			c.Kick(vigie, "main")
			waits, stop := kickedRun(t, c)
			for range ConflictKickScans {
				fire(t, waits)
			}
			stop()
			if v := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(tc.result)); v != 1+ConflictKickScans {
				t.Fatalf("%v %s passes, want %d (start and every kicked scan)", v, tc.result, 1+ConflictKickScans)
			}
		})
	}
}

// TestConflictRunEndedBeforeItStartsReadsNothing: Run with an ended
// context returns without a pass.
func TestConflictRunEndedBeforeItStartsReadsNothing(t *testing.T) {
	g := &conflictGitHub{listErr: map[string]error{vigie: errors.New("listed")}}
	c := conflictReconciler(g, &conflictInbox{}, "vigie")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Run(ctx, runInterval)
	if v := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(lifecycle.ReconcileError)); v != 0 {
		t.Fatalf("%v passes, want none", v)
	}
}
