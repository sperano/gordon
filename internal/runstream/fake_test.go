package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// fakeStore keeps streams in memory and fences writes as the store does:
// a write without the stream's token, or after its end, is ErrLeaseLost.
type fakeStore struct {
	mu        sync.Mutex
	streams   []store.RunStream
	tokens    map[string]string
	ended     map[string]string
	updates   []store.RunStreamUpdate
	limits    []int
	others    []int
	priority  []string
	waiting   map[string]store.StreamWait
	waitErr   error
	claimErr  error
	releases  []time.Duration
	renewErr  error
	recordErr error
	pruneErr  error
	pruned    int64
	renewed   int
}

func newFakeStore(streams ...store.RunStream) *fakeStore {
	f := &fakeStore{tokens: map[string]string{}, ended: map[string]string{}}
	for _, rs := range streams {
		f.streams = append(f.streams, rs)
		f.tokens[rs.TaskUID] = rs.Token
	}
	return f
}

func (f *fakeStore) held(l store.StreamLease) bool {
	return f.tokens[l.TaskUID] == l.Token && l.Token != "" && f.ended[l.TaskUID] == ""
}

func (f *fakeStore) RecordRunStream(_ context.Context, l store.StreamLease, u store.RunStreamUpdate, _ time.Duration,
	_ store.RunEventCaps) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordErr != nil {
		return f.recordErr
	}
	if !f.held(l) {
		return store.ErrLeaseLost
	}
	f.updates = append(f.updates, u)
	if u.Ended != "" {
		f.ended[l.TaskUID] = u.Ended
		f.tokens[l.TaskUID] = ""
	}
	return nil
}

// ClaimRunStreams claims as the store does: the priority streams first,
// then the others, at most c.Others of them, each in its order.
func (f *fakeStore) ClaimRunStreams(_ context.Context, c store.StreamClaim) ([]store.RunStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits, f.others, f.priority = append(f.limits, c.Limit), append(f.others, c.Others), c.Priority
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	var out, left []store.RunStream
	others := 0
	for _, pass := range []bool{true, false} {
		for _, rs := range f.streams {
			if rs.Priority != pass {
				continue
			}
			if len(out) < c.Limit && (rs.Priority || others < c.Others) {
				out = append(out, rs)
				others += other(rs)
			} else {
				left = append(left, rs)
			}
		}
	}
	f.streams = left
	return out, nil
}

func (f *fakeStore) WaitingRunStreams(_ context.Context, priority []string) (map[string]store.StreamWait, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.priority = priority
	return f.waiting, f.waitErr
}

func (f *fakeStore) RenewRunStream(_ context.Context, l store.StreamLease, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renewed++
	if f.renewErr != nil {
		return f.renewErr
	}
	if !f.held(l) {
		return store.ErrLeaseLost
	}
	return nil
}

func (f *fakeStore) ReleaseRunStream(_ context.Context, l store.StreamLease, wait time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tokens[l.TaskUID] != l.Token {
		return store.ErrLeaseLost
	}
	f.tokens[l.TaskUID] = ""
	f.releases = append(f.releases, wait)
	return nil
}

func (f *fakeStore) PruneRunStreams(context.Context, time.Duration) (int64, error) {
	return f.pruned, f.pruneErr
}

// fakeSource answers snapshots and streams from scripts, in order, and
// records the cursors streams were opened at.
type fakeSource struct {
	mu        sync.Mutex
	snapshots []snapResult
	streams   []streamResult
	cursors   []string
	snapped   int
	opened    int
	closed    int
}

type snapResult struct {
	s   Snapshot
	err error
}

// streamResult is a stream's frames, or an error; block keeps the stream
// open (after its frames) until the follower's context ends.
type streamResult struct {
	body  []Frame
	block bool
	err   error
}

func (l *fakeSource) Snapshot(context.Context, string) (Snapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.snapped++
	if len(l.snapshots) == 0 {
		return Snapshot{}, errors.New("no snapshot scripted")
	}
	r := l.snapshots[0]
	l.snapshots = l.snapshots[1:]
	return r.s, r.err
}

func (l *fakeSource) Events(_ context.Context, _ string, epoch string, seq int64) (Frames, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cursors = append(l.cursors, epoch+":"+itoa(seq))
	if len(l.streams) == 0 {
		return nil, errors.New("no stream scripted")
	}
	r := l.streams[0]
	l.streams = l.streams[1:]
	if r.err != nil {
		return nil, r.err
	}
	l.opened++
	return &fakeFrames{src: l, result: r}, nil
}

// checkClosed fails t unless the follower opened want streams and closed
// each of them.
func checkClosed(t *testing.T, l *fakeSource, want int) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.opened != want || l.closed != want {
		t.Errorf("streams opened %d, closed %d; want %d each", l.opened, l.closed, want)
	}
}

// fakeFrames plays a scripted stream: its frames, then errStreamEnded or,
// blocking, the context's error once it ends.
type fakeFrames struct {
	src    *fakeSource
	result streamResult
}

func (f *fakeFrames) Next(ctx context.Context) (Frame, error) {
	if len(f.result.body) > 0 {
		next := f.result.body[0]
		f.result.body = f.result.body[1:]
		return next, nil
	}
	if !f.result.block {
		return Frame{}, errStreamEnded
	}
	<-ctx.Done()
	return Frame{}, ctx.Err()
}

func (f *fakeFrames) Close() {
	f.src.mu.Lock()
	f.src.closed++
	f.src.mu.Unlock()
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// snap is a snapshot at epoch:lastSeq with the given events.
func snap(epoch string, lastSeq int64, events ...string) Snapshot {
	s := Snapshot{Run: json.RawMessage(`{"phase":"running"}`)}
	s.Stream.Epoch, s.Stream.LastSeq = epoch, lastSeq
	for _, e := range events {
		s.Events = append(s.Events, json.RawMessage(e))
	}
	return s
}

// sse is a stream of one frame.
func sse(name, id, data string) []Frame {
	return []Frame{{Event: name, ID: id, Data: data}}
}

func evJSON(id string) string {
	return `{"seq":1,"id":"` + id + `","attempt":"p.c.0","kind":"message"}`
}
