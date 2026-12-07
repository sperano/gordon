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

func newManager(st *fakeStore, lu *fakeLucarne, max int) *Manager {
	return &Manager{Store: st, Follower: &Follower{Lucarne: lu, Store: st, TTL: time.Hour, Caps: DefaultCaps,
		Idle: time.Hour}, Owner: "w", Max: max, RetryWait: testRetryWait, Retention: time.Hour,
		Metrics: metrics.New(), Log: slog.New(slog.DiscardHandler)}
}

func follows(m *Manager, result string) float64 {
	return testutil.ToFloat64(m.Metrics.RunStreamFollows.WithLabelValues(result))
}

func TestManagerFollowsWhatItClaims(t *testing.T) {
	st := newFakeStore(lease("a"), lease("b"), lease("c"))
	st.pruned = 4
	lu := &fakeLucarne{streams: []streamResult{
		{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)},
		{err: errors.New("lucarne: status 503 \"unavailable\"")},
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
	lu := &fakeLucarne{streams: []streamResult{{block: true}}}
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
	lu := &fakeLucarne{streams: []streamResult{{block: true}}}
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
	lu := &fakeLucarne{streams: []streamResult{{body: sse("end", "e:2", `{"seq":2,"reason":"run_finished"}`)}}}
	m := newManager(st, lu, 1)
	m.Tick(ctx(t))
	m.Wait()
	if follows(m, ResultEnded) != 1 {
		t.Fatalf("follows ended %v, want 1", follows(m, ResultEnded))
	}
}
