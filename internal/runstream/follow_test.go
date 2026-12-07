package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

const testUID = "3f8e2a4c-1b2d-4e5f-8a9b-0c1d2e3f4a5b"

var testLease = store.StreamLease{TaskUID: testUID, Token: "t1"}

func newFollower(l Source, s Recorder) *Follower {
	return &Follower{Source: l, Store: s, TTL: time.Minute, Caps: DefaultCaps}
}

func stream(epoch string, seq int64) store.RunStream {
	return store.RunStream{StreamLease: testLease, RunName: "r", VikunjaID: 5, Epoch: epoch, LastSeq: seq}
}

func TestFollowSnapshotThenStreamToItsEnd(t *testing.T) {
	s := snap("e", 2, evJSON("ev1"))
	s.Attempts = []json.RawMessage{json.RawMessage(`{"id":"p.c.0","v":1}`)}
	s.Stream.DroppedEvents = 3
	lu := &fakeSource{snapshots: []snapResult{{s: s}}, streams: []streamResult{{body: slices.Concat(
		sse("transcript", "e:3", evJSON("ev2")),
		sse("attempt", "e:4", `{"seq":4,"attempt":{"id":"p.c.0","v":2}}`),
		sse("live", "", `{"lastSeq":4}`),
		sse("run", "e:5", `{"seq":5,"run":{"phase":"succeeded"}}`),
		sse("end", "e:6", `{"seq":6,"reason":"run_finished"}`))}}}
	st := newFakeStore(stream("", 0))
	if err := newFollower(lu, st).Follow(ctx(t), stream("", 0)); err != nil {
		t.Fatalf("Follow = %v, want nil", err)
	}
	want := []store.RunStreamUpdate{
		{Epoch: "e", LastSeq: 2, Run: s.Run, SourceDropped: 3,
			Attempts: []store.RunAttempt{{ID: "p.c.0", Body: s.Attempts[0]}},
			Events:   []store.RunEvent{{ID: "ev1", Kind: "message", Attempt: "p.c.0", Body: json.RawMessage(evJSON("ev1"))}}},
		{Epoch: "e", LastSeq: 3, SourceDropped: noDropped,
			Events: []store.RunEvent{{ID: "ev2", Kind: "message", Attempt: "p.c.0", Body: json.RawMessage(evJSON("ev2"))}}},
		{Epoch: "e", LastSeq: 4, SourceDropped: noDropped,
			Attempts: []store.RunAttempt{{ID: "p.c.0", Body: json.RawMessage(`{"id":"p.c.0","v":2}`)}}},
		{Epoch: "e", LastSeq: 5, SourceDropped: noDropped, Run: json.RawMessage(`{"phase":"succeeded"}`)},
		{Epoch: "e", LastSeq: 6, SourceDropped: noDropped, Ended: store.StreamRunFinished},
	}
	if !reflect.DeepEqual(st.updates, want) {
		t.Fatalf("updates =\n%+v\nwant\n%+v", st.updates, want)
	}
	if !reflect.DeepEqual(lu.cursors, []string{"e:2"}) {
		t.Fatalf("stream opened at %v, want after the snapshot's e:2", lu.cursors)
	}
	checkClosed(t, lu, 1)
}

func TestFollowResumesAtItsStoredPosition(t *testing.T) {
	lu := &fakeSource{streams: []streamResult{{body: sse("end", "e:8", `{"seq":8,"reason":"run_deleted"}`)}}}
	st := newFakeStore(stream("e", 7))
	if err := newFollower(lu, st).Follow(ctx(t), stream("e", 7)); err != nil {
		t.Fatal(err)
	}
	if lu.snapped != 0 || !reflect.DeepEqual(lu.cursors, []string{"e:7"}) {
		t.Fatalf("snapshots %d, cursors %v; want none and e:7", lu.snapped, lu.cursors)
	}
	if got := st.ended[testUID]; got != store.StreamRunDeleted {
		t.Fatalf("ended %q, want run_deleted", got)
	}
	checkClosed(t, lu, 1)
}

// TestFollowReadsASnapshotAgain: a reset, a new epoch and a skipped seq
// each load a snapshot, and the stream reopens after it.
func TestFollowReadsASnapshotAgain(t *testing.T) {
	for name, first := range map[string][]Frame{
		"reset":     sse("reset", "", `{"epoch":"f","reason":"epoch_changed"}`),
		"new epoch": sse("transcript", "f:8", evJSON("ev9")),
		"seq gap":   sse("transcript", "e:9", evJSON("ev9")),
		"bad id":    sse("run", "e", `{"seq":8,"run":{}}`),
	} {
		t.Run(name, func(t *testing.T) {
			lu := &fakeSource{snapshots: []snapResult{{s: snap("f", 20)}},
				streams: []streamResult{{body: slices.Concat(first, sse("transcript", "e:8", evJSON("never")))},
					{body: sse("end", "f:21", `{"seq":21,"reason":"run_finished"}`)}}}
			st := newFakeStore(stream("e", 7))
			if err := newFollower(lu, st).Follow(ctx(t), stream("e", 7)); err != nil {
				t.Fatal(err)
			}
			if lu.snapped != 1 || !reflect.DeepEqual(lu.cursors, []string{"e:7", "f:20"}) {
				t.Fatalf("snapshots %d, cursors %v; want 1 and e:7, f:20", lu.snapped, lu.cursors)
			}
			if len(st.updates) != 2 || st.updates[0].Epoch != "f" || st.updates[1].Ended != store.StreamRunFinished {
				t.Fatalf("updates = %+v, want the snapshot then the end", st.updates)
			}
			checkClosed(t, lu, 2)
		})
	}
}

func TestFollowEndsARunTheSourceNoLongerHas(t *testing.T) {
	for name, lu := range map[string]*fakeSource{
		"snapshot 404": {snapshots: []snapResult{{err: ErrRunNotFound}}},
		"stream 404":   {streams: []streamResult{{err: ErrRunNotFound}}},
		"stream 204":   {streams: []streamResult{{err: ErrStreamClosed}}},
	} {
		t.Run(name, func(t *testing.T) {
			rs := stream("e", 4)
			want := store.RunStreamUpdate{Epoch: "e", LastSeq: 4, SourceDropped: noDropped, Ended: store.StreamNotFound}
			if name == "snapshot 404" {
				rs = stream("", 0)
				want.Epoch, want.LastSeq = "", 0
			}
			if name == "stream 204" {
				want.Ended = store.StreamClosed
			}
			st := newFakeStore(rs)
			if err := newFollower(lu, st).Follow(ctx(t), rs); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(st.updates, []store.RunStreamUpdate{want}) {
				t.Fatalf("updates = %+v, want %+v", st.updates, want)
			}
			checkClosed(t, lu, 0)
		})
	}
}

func TestFollowFails(t *testing.T) {
	unavailable := errors.New("kube: status 503 \"unavailable\"")
	resets := []streamResult{}
	snaps := []snapResult{}
	for range maxResets + 1 {
		resets = append(resets, streamResult{body: sse("reset", "", `{}`)})
		snaps = append(snaps, snapResult{s: snap("e", 1)})
	}
	for name, c := range map[string]struct {
		lu      *fakeSource
		rs      store.RunStream
		err     error
		message string
		updates int
		streams int
	}{
		"snapshot unavailable": {lu: &fakeSource{snapshots: []snapResult{{err: unavailable}}}, err: unavailable},
		"stream unavailable":   {lu: &fakeSource{streams: []streamResult{{err: unavailable}}}, rs: stream("e", 1), err: unavailable},
		"stream closed early": {lu: &fakeSource{streams: []streamResult{{body: sse("transcript", "e:2", evJSON("a"))}}},
			rs: stream("e", 1), err: errStreamEnded, updates: 1, streams: 1},
		"resets forever": {lu: &fakeSource{snapshots: snaps, streams: resets}, rs: stream("e", 1), err: errTooManyResets,
			updates: maxResets, streams: maxResets + 1},
		"unknown end": {lu: &fakeSource{streams: []streamResult{{body: sse("end", "e:2", `{"reason":"bored"}`)}}},
			rs: stream("e", 1), message: `run end: unknown reason "bored"`, streams: 1},
		"event without id": {lu: &fakeSource{streams: []streamResult{{body: sse("transcript", "e:2", `{"kind":"x"}`)}}},
			rs: stream("e", 1), message: "run event: no id or kind", streams: 1},
		"attempt without id": {lu: &fakeSource{snapshots: []snapResult{{s: func() Snapshot {
			s := snap("e", 1)
			s.Attempts = []json.RawMessage{json.RawMessage(`{"v":1}`)}
			return s
		}()}}}, message: "run attempt: no id"},
		"run update without run": {lu: &fakeSource{streams: []streamResult{{body: sse("run", "e:2", `{"seq":2}`)}}},
			rs: stream("e", 1), message: "run run update: no run", streams: 1},
		"run update with a null run": {lu: &fakeSource{streams: []streamResult{{body: sse("run", "e:2",
			`{"seq":2,"run":null}`)}}}, rs: stream("e", 1), message: "run run update: no run",
			streams: 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFollower(c.lu, newFakeStore(c.rs))
			st := f.Store.(*fakeStore)
			err := f.Follow(ctx(t), c.rs)
			if c.err != nil && !errors.Is(err, c.err) || c.message != "" && (err == nil || err.Error() != c.message) {
				t.Fatalf("Follow = %v, want %v%s", err, c.err, c.message)
			}
			if len(st.updates) != c.updates {
				t.Fatalf("%d updates, want %d", len(st.updates), c.updates)
			}
			checkClosed(t, c.lu, c.streams)
		})
	}
}

func TestFollowStopsOnALostLease(t *testing.T) {
	lu := &fakeSource{streams: []streamResult{{body: slices.Concat(sse("transcript", "e:2", evJSON("a")),
		sse("transcript", "e:3", evJSON("b")))}}}
	st := newFakeStore(stream("e", 1))
	st.tokens[testUID] = "another"
	if err := newFollower(lu, st).Follow(ctx(t), stream("e", 1)); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("Follow = %v, want ErrLeaseLost", err)
	}
	if len(st.updates) != 0 {
		t.Fatalf("updates = %+v, want none", st.updates)
	}
	checkClosed(t, lu, 1)
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return c
}

func TestSplitID(t *testing.T) {
	for id, want := range map[string]bool{"e:1": true, "e:0": false, ":1": false, "e": false, "e:x": false,
		"e:-1": false} {
		if _, _, ok := splitID(id); ok != want {
			t.Errorf("splitID(%q) ok = %v, want %v", id, ok, want)
		}
	}
	if epoch, seq, _ := splitID("ab:12"); epoch != "ab" || seq != 12 {
		t.Fatalf("splitID(ab:12) = %s, %d", epoch, seq)
	}
}
