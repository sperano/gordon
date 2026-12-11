package ghlife

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// threeConflicts are vigie's PRs 4, 5 and 6, each in conflict on main,
// listed in reverse: only the delivery-key order queues them 4, 5, 6.
func threeConflicts() (*conflictGitHub, *conflictInbox) {
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{}, fresh: map[string]event.PullRequest{}}
	var prs []event.PullRequest
	for _, n := range []int{6, 5, 4} {
		pr := conflictPR(vigie, n, "kelos/vikunja-"+string(rune('0'+n)), "main")
		prs = append(prs, pr)
		g.fresh[prKey(vigie, n)] = dirty(pr)
	}
	g.open[vigie] = openListing(prs...)
	return g, &conflictInbox{defaults: map[string]string{"vigie": "claude-sonnet"}}
}

// queuedPRs are the pull request numbers of the queued deliveries, in
// order.
func queuedPRs(t *testing.T, ds []store.Delivery) []int {
	t.Helper()
	var out []int
	for _, d := range ds {
		ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, ev.GitHub.PullRequest.Number)
	}
	return out
}

func deferrals(c *ConflictReconciler, reason string) float64 {
	return testutil.ToFloat64(c.Metrics.ConflictReconcileDeferrals.WithLabelValues(reason))
}

func coreLimit(remaining int, resets time.Time) []store.GitHubRateLimit {
	return []store.GitHubRateLimit{{Resource: "core", Limit: 9300, Remaining: remaining, Used: 9300 - remaining,
		ResetsAt: resets}}
}

// TestConflictCapQueuesOnlyTheFreeSlots: with one of three slots in
// flight, a pass queues two conflicts and holds the third back; once
// the first two are taken and one slot is free, the next pass queues
// the third.
func TestConflictCapQueuesOnlyTheFreeSlots(t *testing.T) {
	g, s := threeConflicts()
	s.inFlight = 1
	c := conflictReconciler(g, s, "vigie")
	c.MaxRuns = 3
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{4, 5}) {
		t.Fatalf("queued PRs %v, want [4 5]: the free slots, in key order", got)
	}
	if want := []string{"pr-conflict github/delivery/gordon-conflict/"}; !slices.Equal(s.inFlightAsked, want) {
		t.Errorf("in-flight asked %v, want %v", s.inFlightAsked, want)
	}
	if n := deferrals(c, DeferCap); n != 1 {
		t.Errorf("cap deferrals %v, want 1", n)
	}
	if n := testutil.ToFloat64(c.Metrics.ConflictReconcileQueued); n != 2 {
		t.Errorf("queued counted %v, want 2", n)
	}
	s.taken = map[string]bool{}
	for _, name := range s.asked {
		if !strings.Contains(name, "-conflict-6-") {
			s.taken[name] = true
		}
	}
	s.queued, s.inFlight = nil, 2
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{6}) {
		t.Fatalf("second pass queued PRs %v, want [6]: the one held back", got)
	}
	if n := deferrals(c, DeferCap); n != 1 {
		t.Errorf("cap deferrals after the second pass %v, want still 1", n)
	}
}

// TestConflictCapFullReadsNothing: with the cap's runs in flight, a
// pass reads no pull request, queues nothing and is no failure.
func TestConflictCapFullReadsNothing(t *testing.T) {
	g, s := threeConflicts()
	s.inFlight = 2
	c := conflictReconciler(g, s, "vigie")
	c.MaxRuns = 2
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(g.reads) != 0 || len(s.queued) != 0 {
		t.Fatalf("reads %v, queued %d: want none", g.reads, len(s.queued))
	}
	if n := deferrals(c, DeferCap); n != 1 {
		t.Errorf("cap deferrals %v, want 1", n)
	}
	if n := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(ReconcileOK)); n != 1 {
		t.Errorf("ok passes %v, want 1: a deferral is not a failure", n)
	}
}

// TestConflictUnboundedAsksNoCount: MaxRuns off queues every conflict
// without counting the runs in flight.
func TestConflictUnboundedAsksNoCount(t *testing.T) {
	g, s := threeConflicts()
	s.inFlight = 100
	c := conflictReconciler(g, s, "vigie")
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{4, 5, 6}) || len(s.inFlightAsked) != 0 {
		t.Fatalf("queued PRs %v, in-flight asked %v: want all three, no count", got, s.inFlightAsked)
	}
	if n := deferrals(c, DeferCap); n != 0 {
		t.Errorf("cap deferrals %v, want 0", n)
	}
}

// TestConflictRateFloor: a core budget below the floor before its reset
// holds every conflict back without a read or a count; at the floor, or
// once the reading's reset passed, or on another resource, the pass
// queues as usual.
func TestConflictRateFloor(t *testing.T) {
	now := time.Unix(7200*5+30, 0)
	cases := map[string]struct {
		limits   []store.GitHubRateLimit
		deferred bool
	}{
		"below the floor before the reset": {coreLimit(999, now.Add(time.Minute)), true},
		"at the floor":                     {coreLimit(1000, now.Add(time.Minute)), false},
		"reset passed":                     {coreLimit(10, now), false},
		"graphql below the floor": {[]store.GitHubRateLimit{{Resource: "graphql", Remaining: 0,
			ResetsAt: now.Add(time.Minute)}}, false},
		"no reading": {nil, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g, s := threeConflicts()
			s.limits = tc.limits
			c := conflictReconciler(g, s, "vigie")
			c.RateFloor, c.MaxRuns = 1000, 5
			if err := c.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := queuedPRs(t, s.queued)
			if tc.deferred {
				if len(got) != 0 || len(g.reads) != 0 || len(s.inFlightAsked) != 0 || deferrals(c, DeferRateFloor) != 1 {
					t.Fatalf("queued %v, reads %v, counts %v, floor deferrals %v: want nothing but one deferral",
						got, g.reads, s.inFlightAsked, deferrals(c, DeferRateFloor))
				}
				return
			}
			if !slices.Equal(got, []int{4, 5, 6}) || deferrals(c, DeferRateFloor) != 0 {
				t.Fatalf("queued %v, floor deferrals %v: want all three, none", got, deferrals(c, DeferRateFloor))
			}
		})
	}
}

// TestConflictAdmissionReadErrors: a failed rate limit or in-flight read
// fails the pass before any GitHub read, and queues nothing.
func TestConflictAdmissionReadErrors(t *testing.T) {
	cases := map[string]struct {
		set  func(*conflictInbox)
		want string
	}{
		"rate limits": {func(s *conflictInbox) { s.limitsErr = errors.New("db down") }, "github rate limits: db down"},
		"in flight":   {func(s *conflictInbox) { s.inFlightErr = errors.New("db down") }, "conflict runs in flight: db down"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g, s := threeConflicts()
			tc.set(s)
			c := conflictReconciler(g, s, "vigie")
			c.RateFloor, c.MaxRuns = 1000, 2
			err := c.Once(context.Background())
			if err == nil || err.Error() != tc.want {
				t.Fatalf("Once = %v, want %q", err, tc.want)
			}
			if len(g.reads) != 0 || len(s.queued) != 0 {
				t.Errorf("reads %v, queued %d: want none", g.reads, len(s.queued))
			}
			if n := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues(ReconcileError)); n != 1 {
				t.Errorf("error passes %v, want 1", n)
			}
		})
	}
}

// TestConflictCapSkipsADeliveryAlreadyStored: a conflict whose delivery
// is still pending in the inbox is counted in flight and takes no slot
// of its own: the free slot goes to the next conflict.
func TestConflictCapSkipsADeliveryAlreadyStored(t *testing.T) {
	g, s := threeConflicts()
	c := conflictReconciler(g, s, "vigie")
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.stored = map[string]bool{s.queued[0].DeliveryKey: true}
	s.queued, s.inFlight = nil, 1
	c.MaxRuns = 2
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{5}) {
		t.Fatalf("queued PRs %v, want [5]: PR 4's delivery is pending already", got)
	}
	if n := deferrals(c, DeferCap); n != 1 {
		t.Errorf("cap deferrals %v, want 1 (PR 6)", n)
	}
}

// TestConflictStoredReadErrorFailsThePass: a failed read of the stored
// deliveries fails the pass and queues nothing.
func TestConflictStoredReadErrorFailsThePass(t *testing.T) {
	g, s := threeConflicts()
	s.storedErr = errors.New("db down")
	c := conflictReconciler(g, s, "vigie")
	c.MaxRuns = 2
	err := c.Once(context.Background())
	if want := "conflict deliveries stored: db down"; err == nil || err.Error() != want {
		t.Fatalf("Once = %v, want %q", err, want)
	}
	if len(s.queued) != 0 {
		t.Errorf("queued %d, want none", len(s.queued))
	}
}

// TestConflictRunRescansAKickedRepositoryWhileTheCapHoldsConflicts: a
// kicked scan that reads nothing (the cap full) or holds conflicts back
// is run again, and stops once every conflict is queued.
func TestConflictRunRescansAKickedRepositoryWhileTheCapHoldsConflicts(t *testing.T) {
	g, s := threeConflicts()
	s.inFlight = 1
	c, clock := kickTest(g, s, "vigie")
	c.MaxRuns = 1
	c.Kick(vigie, "main")
	waits, stop := kickedRun(t, c, clock)
	fire(t, waits, clock, ConflictKickDelay, ConflictKickDelay) // cap full: nothing read, scanned again
	w := next(t, waits, ConflictKickDelay)
	if len(g.reads) != 0 {
		t.Fatalf("reads %v with the cap full, want none", g.reads)
	}
	s.inFlight = 0
	w.fire(clock, 2*ConflictKickDelay) // one slot: PR 4 queued, 5 and 6 held, scanned again
	w = next(t, waits, ConflictKickDelay)
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{4}) {
		t.Fatalf("queued PRs %v, want [4]", got)
	}
	c.MaxRuns = 0
	w.fire(clock, 3*ConflictKickDelay) // unbounded: 5 and 6 queued, no further scan
	stop()
	if got := queuedPRs(t, s.queued); !slices.Equal(got, []int{4, 5, 6}) {
		t.Fatalf("queued PRs %v, want [4 5 6]", got)
	}
}
