package runstream

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

const testRetryWait = 30 * time.Second

func lease(uid string) store.RunStream {
	return store.RunStream{StreamLease: store.StreamLease{TaskUID: uid, Token: "t-" + uid}, RunName: "r-" + uid,
		VikunjaID: 5, Epoch: "e", LastSeq: 1}
}

func newManager(st *fakeStore, lu *fakeSource, max int) *Manager {
	return &Manager{Store: st, Follower: &Follower{Source: lu, Store: st, TTL: time.Hour, Caps: DefaultCaps},
		Owner: "w", Max: max, RetryWait: testRetryWait, Retention: time.Hour,
		Metrics: metrics.New(), Log: slog.New(slog.DiscardHandler)}
}

func follows(m *Manager, result string) float64 {
	return testutil.ToFloat64(m.Metrics.RunStreamFollows.WithLabelValues(result))
}

func TestManagerFollowsWhatItClaims(t *testing.T) {
	st := newFakeStore(lease("a"), lease("b"), lease("c"))
	st.pruned = 4
	lu := &fakeSource{streams: []streamResult{
		{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)},
		{err: errors.New("kube: status 503 \"unavailable\"")},
	}}
	m := newManager(st, lu, 2)
	m.Tick(ctx(t))
	m.Wait()
	if got := testutil.ToFloat64(m.Metrics.RunStreamsPruned); got != 4 {
		t.Fatalf("pruned %v, want 4", got)
	}
	if follows(m, ResultEnded) != 1 || follows(m, ResultError) != 1 {
		t.Fatalf("follows ended %v, error %v; want 1 each", follows(m, ResultEnded), follows(m, ResultError))
	}
	// The failed follow waits RetryWait; the ended one has no lease left.
	if !reflect.DeepEqual(st.releases, []time.Duration{testRetryWait}) {
		t.Fatalf("releases = %v, want one after RetryWait", st.releases)
	}
	// Both slots free again: the next tick claims up to two.
	lu.streams = []streamResult{{body: sse("end", "e:2", `{"seq":2,"reason":"run_deleted"}`)}}
	m.Tick(ctx(t))
	m.Wait()
	if !reflect.DeepEqual(st.limits, []int{2, 2}) {
		t.Fatalf("claim limits = %v, want [2 2]", st.limits)
	}
	if follows(m, ResultEnded) != 2 {
		t.Fatalf("follows ended %v, want 2", follows(m, ResultEnded))
	}
}

func TestManagerClaimsOnlyFreeSlots(t *testing.T) {
	st := newFakeStore(lease("a"))
	lu := &fakeSource{streams: []streamResult{{block: true}}}
	m := newManager(st, lu, 1)
	c, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Tick(c)
	m.Tick(c) // the one slot is taken: no claim
	if !reflect.DeepEqual(st.limits, []int{1}) {
		t.Fatalf("claim limits = %v, want [1]", st.limits)
	}
	cancel()
	m.Wait()
	// A stopped follow gives its lease up at once.
	if follows(m, ResultStopped) != 1 || !reflect.DeepEqual(st.releases, []time.Duration{0}) {
		t.Fatalf("stopped %v, releases %v; want 1 and [0]", follows(m, ResultStopped), st.releases)
	}
}

func TestManagerStopsAFollowWhoseLeaseIsLost(t *testing.T) {
	st := newFakeStore(lease("a"))
	st.renewErr = store.ErrLeaseLost
	lu := &fakeSource{streams: []streamResult{{block: true}}}
	m := newManager(st, lu, 1)
	m.Follower.TTL = 3 * time.Millisecond // renewed (and lost) every millisecond
	m.Tick(ctx(t))
	m.Wait()
	if follows(m, ResultLeaseLost) != 1 || len(st.releases) != 0 {
		t.Fatalf("lease lost %v, releases %v; want 1 and none", follows(m, ResultLeaseLost), st.releases)
	}
}

func TestManagerKeepsFollowingWhenPruneFails(t *testing.T) {
	st := newFakeStore(lease("a"))
	st.pruneErr = errors.New("db down")
	lu := &fakeSource{streams: []streamResult{{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)}}}
	m := newManager(st, lu, 1)
	m.Tick(ctx(t))
	m.Wait()
	if follows(m, ResultEnded) != 1 {
		t.Fatalf("follows ended %v, want 1", follows(m, ResultEnded))
	}
}

// priorityLease is lease(uid) of a run of PriorityFamilies.
func priorityLease(uid string) store.RunStream {
	rs := lease(uid)
	rs.Priority = true
	return rs
}

// TestManagerKeepsSlotsForTheOwnersRuns: of 4 followers, other streams
// take at most 3, even with more waiting; the last goes to a run the
// owner waits on, claimed with PriorityFamilies.
func TestManagerKeepsSlotsForTheOwnersRuns(t *testing.T) {
	st := newFakeStore(lease("a"), lease("b"), lease("c"), lease("d"))
	lu := &fakeSource{streams: []streamResult{{block: true}, {block: true}, {block: true}, {block: true}}}
	m := newManager(st, lu, 4)
	c, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Tick(c)
	st.mu.Lock()
	st.streams = append(st.streams, priorityLease("p"))
	st.mu.Unlock()
	m.Tick(c)
	m.Tick(c) // every slot is taken: no claim
	cancel()
	m.Wait()
	if !reflect.DeepEqual(st.limits, []int{4, 1}) || !reflect.DeepEqual(st.others, []int{3, 0}) {
		t.Fatalf("claims (limit, others) = %v, %v; want [4 1], [3 0]", st.limits, st.others)
	}
	wantPriority := []string{"task-implement", "task-discuss", "task-followup", "task-followup-answer",
		"task-followup-discuss", "task-wake", "task-wake-discuss", "alert-triage"}
	if !reflect.DeepEqual(st.priority, wantPriority) {
		t.Fatalf("priority families = %v, want %v", st.priority, wantPriority)
	}
	if len(st.streams) != 1 || st.streams[0].TaskUID != "d" {
		t.Fatalf("left unclaimed %v, want d", st.streams)
	}
	if follows(m, ResultStopped) != 4 {
		t.Fatalf("stopped %v, want 4", follows(m, ResultStopped))
	}
}

// TestManagerFreesAnOtherSlotWhenItsFollowEnds: an ended follow of
// another stream gives its slot back to the other streams.
func TestManagerFreesAnOtherSlotWhenItsFollowEnds(t *testing.T) {
	st := newFakeStore(lease("a"))
	lu := &fakeSource{streams: []streamResult{{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)}}}
	m := newManager(st, lu, 4)
	m.Tick(ctx(t))
	m.Wait()
	m.Tick(ctx(t))
	if !reflect.DeepEqual(st.others, []int{3, 3}) {
		t.Fatalf("others = %v, want [3 3]", st.others)
	}
}

// TestManagerWithOneFollowerKeepsNoSlot: below prioritySlotDivisor
// followers no slot is kept, so other streams are still followed.
func TestManagerWithOneFollowerKeepsNoSlot(t *testing.T) {
	st := newFakeStore(lease("a"))
	lu := &fakeSource{streams: []streamResult{{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)}}}
	m := newManager(st, lu, 1)
	m.Tick(ctx(t))
	m.Wait()
	if !reflect.DeepEqual(st.others, []int{1}) || follows(m, ResultEnded) != 1 {
		t.Fatalf("others %v, ended %v; want [1] and 1", st.others, follows(m, ResultEnded))
	}
}

func waitingGauge(m *Manager, gauge string, class string) float64 {
	if gauge == "age" {
		return testutil.ToFloat64(m.Metrics.RunStreamsWaitingAge.WithLabelValues(class))
	}
	return testutil.ToFloat64(m.Metrics.RunStreamsWaiting.WithLabelValues(class))
}

// TestManagerMeasuresTheWaitingStreams: each tick sets the waiting
// gauges from the store; a failed read leaves them as they were.
func TestManagerMeasuresTheWaitingStreams(t *testing.T) {
	st := newFakeStore()
	st.waiting = map[string]store.StreamWait{store.StreamClassTask: {Count: 2, Oldest: 90 * time.Second},
		store.StreamClassBackfill: {Count: 7, Oldest: time.Hour}}
	m := newManager(st, &fakeSource{}, 1)
	m.Tick(ctx(t))
	want := map[string][2]float64{store.StreamClassTask: {2, 90}, store.StreamClassOther: {0, 0},
		store.StreamClassBackfill: {7, 3600}}
	check := func(when string) {
		t.Helper()
		for class, w := range want {
			if n, age := waitingGauge(m, "count", class), waitingGauge(m, "age", class); n != w[0] || age != w[1] {
				t.Fatalf("%s: %s waiting %v for %vs, want %v for %vs", when, class, n, age, w[0], w[1])
			}
		}
	}
	check("after a read")
	st.waitErr = errors.New("db down")
	st.waiting = nil
	m.Tick(ctx(t))
	check("after a failed read")
	st.waitErr = nil
	st.waiting = map[string]store.StreamWait{store.StreamClassBackfill: {Count: 1, Oldest: time.Minute}}
	m.Tick(ctx(t))
	want = map[string][2]float64{store.StreamClassTask: {0, 0}, store.StreamClassOther: {0, 0},
		store.StreamClassBackfill: {1, 60}}
	check("after a read without the task class")
}

// TestManagerFreesTheSlotsOfAFailedClaim: a claim the store refuses
// gives every slot it reserved back, so the next tick claims them all.
func TestManagerFreesTheSlotsOfAFailedClaim(t *testing.T) {
	st := newFakeStore()
	st.claimErr = errors.New("db down")
	m := newManager(st, &fakeSource{}, 4)
	m.Tick(ctx(t))
	st.claimErr = nil
	m.Tick(ctx(t))
	m.Wait()
	if !reflect.DeepEqual(st.limits, []int{4, 4}) || !reflect.DeepEqual(st.others, []int{3, 3}) {
		t.Fatalf("claims (limit, others) = %v, %v; want [4 4], [3 3]", st.limits, st.others)
	}
}
