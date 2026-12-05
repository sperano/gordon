package ghlife

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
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

// kickEpoch is when a kick test starts, within one conflict requeue
// window so its delivery keys do not change while its clock advances.
var kickEpoch = time.Unix(7200*5+30, 0)

// kickClock is a kick test's clock, read by Kick and by Run.
type kickClock struct {
	mu  sync.Mutex
	now time.Time
}

func (k *kickClock) Now() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.now
}

// at sets the clock to d after kickEpoch.
func (k *kickClock) at(d time.Duration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.now = kickEpoch.Add(d)
}

// kickWait is one wait Run asked for: how long, and the channel the test
// fires it on.
type kickWait struct {
	d  time.Duration
	ch chan time.Time
}

// kickedRun runs c.Run with a controlled clock and After: each wait Run
// asks for is sent on the returned channel, and fires when the test
// sends on it. stop cancels Run and fails the test if Run asks for
// another wait before it returns.
func kickedRun(t *testing.T, c *ConflictReconciler, clock *kickClock) (waits <-chan kickWait, stop func()) {
	t.Helper()
	asked := make(chan kickWait)
	c.After = func(d time.Duration) <-chan time.Time {
		ch := make(chan time.Time)
		asked <- kickWait{d, ch}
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

// kickTest is a reconciler on a clock at kickEpoch.
func kickTest(g *conflictGitHub, s *conflictInbox, projects ...string) (*ConflictReconciler, *kickClock) {
	clock := &kickClock{now: kickEpoch}
	c := conflictReconciler(g, s, projects...)
	c.Now = clock.Now
	return c, clock
}

// next takes Run's next wait and checks it lasts want.
func next(t *testing.T, waits <-chan kickWait, want time.Duration) kickWait {
	t.Helper()
	w := <-waits
	if w.d != want {
		t.Errorf("waited %v, want %v", w.d, want)
	}
	return w
}

// fire moves the clock to at and fires w.
func (w kickWait) fire(clock *kickClock, at time.Duration) {
	clock.at(at)
	w.ch <- time.Time{}
}

// fire takes Run's next wait, checks it lasts want, moves the clock to
// at and fires it.
func fire(t *testing.T, waits <-chan kickWait, clock *kickClock, want, at time.Duration) {
	t.Helper()
	next(t, waits, want).fire(clock, at)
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
		got = append(got, (<-c.kickChan()).repo)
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
	c, clock := kickTest(g, s, "vigie", "cocovm")
	c.Kick(vigie, "main")
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	fire(t, waits, clock, ConflictKickDelay, ConflictKickDelay)   // mergeability still unknown: scanned again
	fire(t, waits, clock, ConflictKickDelay, 2*ConflictKickDelay) // in conflict: queued, no further scan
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
			c, clock := kickTest(tc.g, &conflictInbox{}, "vigie")
			c.Kick(vigie, "main")
			waits, stop := kickedRun(t, c, clock)
			for i := range ConflictKickScans {
				fire(t, waits, clock, ConflictKickDelay, time.Duration(i+1)*ConflictKickDelay)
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

// kickLater is when the second push of a timing test is heard: before
// the first push's scan is due.
const kickLater = 7 * time.Second

// TestConflictRunScansALaterKickOfAnotherRepositoryAfterItsOwnDelay: a
// push to another repository while a scan waits is scanned
// ConflictKickDelay after that push, not with the waiting scan.
func TestConflictRunScansALaterKickOfAnotherRepositoryAfterItsOwnDelay(t *testing.T) {
	pr := clean(conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol"))
	other := clean(conflictPR(cocovm, 7, "kelos/vikunja-8", "main", "kelos:gpt-sol"))
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr), cocovm: openListing(other)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): pr, prKey(cocovm, 7): other}}
	c, clock := kickTest(g, &conflictInbox{}, "vigie", "cocovm")
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	first := next(t, waits, ConflictKickDelay)
	clock.at(kickLater)
	c.Kick(cocovm, "main")
	first.fire(clock, ConflictKickDelay)                          // vigie only
	fire(t, waits, clock, kickLater, kickLater+ConflictKickDelay) // cocovm, its own delay later
	stop()
	want := []string{prKey(vigie, 4), prKey(cocovm, 7)}
	if len(g.reads) != 2+len(want) || !slices.Equal(g.reads[2:], want) {
		t.Fatalf("reads %v, want the start pass's two, then %v (vigie's kicked scan, then cocovm's)", g.reads, want)
	}
}

// TestConflictRunPostponesAWaitingScanOnAnotherPush: a second push to a
// repository whose scan waits postpones the scan to ConflictKickDelay
// after that push.
func TestConflictRunPostponesAWaitingScanOnAnotherPush(t *testing.T) {
	pr := clean(conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol"))
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): pr}}
	c, clock := kickTest(g, &conflictInbox{}, "vigie")
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	first := next(t, waits, ConflictKickDelay)
	clock.at(kickLater)
	c.Kick(vigie, "main")
	first.fire(clock, ConflictKickDelay)                          // not due: no scan
	fire(t, waits, clock, kickLater, kickLater+ConflictKickDelay) // scanned
	stop()
	if n := countReads(g, prKey(vigie, 4)); n != 2 {
		t.Fatalf("%d reads, want 2 (start, one kicked scan): %v", n, g.reads)
	}
}

// TestConflictRunPassesOnEveryTick: with no kick, Run passes over every
// Workspace at start and on each tick of its interval, and stops its
// ticker when it returns.
func TestConflictRunPassesOnEveryTick(t *testing.T) {
	pr := clean(conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol"))
	other := clean(conflictPR(cocovm, 7, "kelos/vikunja-8", "main", "kelos:gpt-sol"))
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr), cocovm: openListing(other)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): pr, prKey(cocovm, 7): other}}
	c := conflictReconciler(g, &conflictInbox{}, "vigie", "cocovm")
	ticks := make(chan time.Time)
	var paced time.Duration
	stopped := false
	c.Tick = func(d time.Duration) (<-chan time.Time, func()) {
		paced = d
		return ticks, func() { stopped = true }
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, runInterval)
	}()
	ticks <- time.Time{}
	ticks <- time.Time{} // taken only once the first tick's pass is done
	cancel()
	<-done
	if paced != runInterval || !stopped {
		t.Fatalf("ticker paced %v, stopped %v; want %v, stopped", paced, stopped, runInterval)
	}
	for _, key := range []string{prKey(vigie, 4), prKey(cocovm, 7)} {
		if n := countReads(g, key); n != 3 {
			t.Fatalf("%d reads of %s, want 3 (start and two ticks): %v", n, key, g.reads)
		}
	}
	if v := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(lifecycle.ReconcileOK)); v != 3 {
		t.Fatalf("%v passes, want 3", v)
	}
}

// TestConflictRunRestartsTheBudgetOnAnotherPush: a push to a repository
// whose kicked scans already spent part of the budget gives it a full
// ConflictKickScans more.
func TestConflictRunRestartsTheBudgetOnAnotherPush(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): pr}}
	c, clock := kickTest(g, &conflictInbox{}, "vigie")
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	fire(t, waits, clock, ConflictKickDelay, ConflictKickDelay) // one scan spent
	second := next(t, waits, ConflictKickDelay)
	pushed := ConflictKickDelay + kickLater
	clock.at(pushed)
	c.Kick(vigie, "main")
	second.fire(clock, 2*ConflictKickDelay) // not due: no scan
	fire(t, waits, clock, pushed-ConflictKickDelay, pushed+ConflictKickDelay)
	for i := 1; i < ConflictKickScans; i++ {
		fire(t, waits, clock, ConflictKickDelay, pushed+time.Duration(i+1)*ConflictKickDelay)
	}
	stop()
	if v := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(lifecycle.ReconcileOK)); v != 2+ConflictKickScans {
		t.Fatalf("%v passes, want %d (start, one scan, then a full budget)", v, 2+ConflictKickScans)
	}
}

// TestConflictRunWaitsFromThePushNotFromItsReceipt: a kicked scan is due
// ConflictKickDelay after Kick heard the push, even when Run reads the
// kick later.
func TestConflictRunWaitsFromThePushNotFromItsReceipt(t *testing.T) {
	pr := clean(conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol"))
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): pr}}
	c, clock := kickTest(g, &conflictInbox{}, "vigie")
	c.Kick(vigie, "main")
	clock.at(kickLater)
	waits, stop := kickedRun(t, c, clock)
	fire(t, waits, clock, ConflictKickDelay-kickLater, ConflictKickDelay)
	stop()
	if n := countReads(g, prKey(vigie, 4)); n != 2 {
		t.Fatalf("%d reads, want 2 (start, one kicked scan): %v", n, g.reads)
	}
}

// slowScan is how long the kicked scan of the re-arm test takes.
const slowScan = 9 * time.Second

// TestConflictRunRearmsForAKickHeardDuringASlowScan: a push heard while
// a slow scan reschedules another repository later is scanned its own
// ConflictKickDelay after the push, not at the later wait.
func TestConflictRunRearmsForAKickHeardDuringASlowScan(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:gpt-sol")
	other := clean(conflictPR(cocovm, 7, "kelos/vikunja-8", "main", "kelos:gpt-sol"))
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr), cocovm: openListing(other)},
		seq:   map[string][]event.PullRequest{prKey(vigie, 4): {pr, pr}},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): clean(pr), prKey(cocovm, 7): other}}
	c, clock := kickTest(g, &conflictInbox{}, "vigie", "cocovm")
	heard := ConflictKickDelay + time.Second
	g.onRead = func(key string) {
		if key == prKey(vigie, 4) && countReads(g, key) == 2 { // vigie's kicked scan
			clock.at(heard)
			c.Kick(cocovm, "main")
			clock.at(ConflictKickDelay + slowScan)
		}
	}
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	fire(t, waits, clock, ConflictKickDelay, ConflictKickDelay) // vigie: unknown, rescheduled
	next(t, waits, ConflictKickDelay)                           // armed for vigie, superseded
	fire(t, waits, clock, heard-slowScan, heard+ConflictKickDelay)
	fire(t, waits, clock, slowScan-time.Second, 2*ConflictKickDelay+slowScan) // vigie: clean
	stop()
	want := []string{prKey(cocovm, 7), prKey(vigie, 4)}
	if len(g.reads) != 3+len(want) || !slices.Equal(g.reads[3:], want) {
		t.Fatalf("reads %v, want the start pass and vigie's scan, then %v (cocovm at its own due time, then vigie)", g.reads, want)
	}
}
