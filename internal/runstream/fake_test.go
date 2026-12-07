package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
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

func (f *fakeStore) ClaimRunStreams(_ context.Context, _ string, limit int, _ time.Duration) ([]store.RunStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits = append(f.limits, limit)
	n := min(limit, len(f.streams))
	out := f.streams[:n]
	f.streams = f.streams[n:]
	return out, nil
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

// fakeLucarne answers snapshots and streams from scripts, in order, and
// records the cursors streams were opened at.
type fakeLucarne struct {
	mu        sync.Mutex
	snapshots []snapResult
	streams   []streamResult
	cursors   []string
	snapped   int
}

type snapResult struct {
	s   Snapshot
	err error
}

// streamResult is a stream's body, or an error; block keeps the body
// open (after body) until the request's context ends.
type streamResult struct {
	body  string
	block bool
	err   error
}

func (l *fakeLucarne) Snapshot(context.Context, string) (Snapshot, error) {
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

func (l *fakeLucarne) Events(ctx context.Context, _ string, epoch string, seq int64) (io.ReadCloser, error) {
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
	if !r.block {
		return io.NopCloser(strings.NewReader(r.body)), nil
	}
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(r.body)) //nolint:errcheck // the reader closes on cancel
		<-ctx.Done()
		pw.CloseWithError(ctx.Err())
	}()
	return pr, nil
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

// sse is one server-sent event.
func sse(name, id, data string) string {
	out := "event: " + name + "\n"
	if id != "" {
		out += "id: " + id + "\n"
	}
	return out + "data: " + data + "\n\n"
}

func evJSON(id string) string {
	return `{"seq":1,"id":"` + id + `","attempt":"p.c.0","kind":"message"}`
}
