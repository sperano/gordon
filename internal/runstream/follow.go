package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/podlog/contract"
	"github.com/sperano/gordon/internal/store"
)

// maxResets bounds the snapshots one follow loads after the first: a
// stream reset more often is left for a later claim.
const maxResets = 3

// snapshotTimeout bounds one snapshot read, its body included.
const snapshotTimeout = 2 * time.Minute

// noDropped leaves a stream's source dropped count as it is.
const noDropped = -1

// errTooManyResets is a follow whose stream kept resetting.
var errTooManyResets = errors.New("run events: stream reset too often")

// Recorder writes a followed stream, fenced by its lease.
type Recorder interface {
	RecordRunStream(ctx context.Context, l store.StreamLease, u store.RunStreamUpdate, ttl time.Duration,
		caps store.RunEventCaps) error
}

// Follower follows one run's stream into the store.
type Follower struct {
	Source Source
	Store  Recorder
	// TTL is the lease each write renews.
	TTL  time.Duration
	Caps store.RunEventCaps

	// loading holds one snapshot in memory at a time: a snapshot can
	// weigh tens of MiB, and the follows share the worker's memory.
	loading sync.Mutex
}

// cursor is the position a follow has written: the source's epoch ("" when
// a snapshot must be read) and seq.
type cursor struct {
	epoch string
	seq   int64
}

// Follow writes rs's stream from its stored position until the stream
// ended (nil) or failed. A stream with no position, a reset, a new epoch
// or a seq that does not follow the last starts from a snapshot again;
// events already stored are skipped by their id.
func (f *Follower) Follow(ctx context.Context, rs store.RunStream) error {
	pos := cursor{epoch: rs.Epoch, seq: rs.LastSeq}
	for resets := 0; ; resets++ {
		if resets > maxResets {
			return errTooManyResets
		}
		if pos.epoch == "" {
			done, err := f.snapshot(ctx, rs.StreamLease, &pos)
			if err != nil || done {
				return err
			}
		}
		done, err := f.stream(ctx, rs.StreamLease, &pos)
		if err != nil || done {
			return err
		}
	}
}

// snapshot writes the run's snapshot; done when the source no longer
// knows the run (its stream ended so).
func (f *Follower) snapshot(ctx context.Context, l store.StreamLease, pos *cursor) (bool, error) {
	f.loading.Lock()
	defer f.loading.Unlock()
	sctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	s, err := f.Source.Snapshot(sctx, l.TaskUID)
	if errors.Is(err, ErrRunNotFound) {
		return true, f.end(ctx, l, *pos, store.StreamNotFound)
	}
	if err != nil {
		return false, err
	}
	u := store.RunStreamUpdate{Epoch: s.Stream.Epoch, LastSeq: s.Stream.LastSeq, Run: s.Run,
		SourceDropped: s.Stream.DroppedEvents}
	for _, raw := range s.Attempts {
		a, err := attempt(raw)
		if err != nil {
			return false, err
		}
		u.Attempts = append(u.Attempts, a)
	}
	for _, raw := range s.Events {
		e, err := event(raw)
		if err != nil {
			return false, err
		}
		u.Events = append(u.Events, e)
	}
	if err := f.Store.RecordRunStream(ctx, l, u, f.TTL, f.Caps); err != nil {
		return false, err
	}
	*pos = cursor{epoch: s.Stream.Epoch, seq: s.Stream.LastSeq}
	return false, nil
}

// end records that nothing more will come, and why.
func (f *Follower) end(ctx context.Context, l store.StreamLease, pos cursor, reason string) error {
	return f.Store.RecordRunStream(ctx, l, store.RunStreamUpdate{Epoch: pos.epoch, LastSeq: pos.seq,
		SourceDropped: noDropped, Ended: reason}, f.TTL, f.Caps)
}

// stream writes the stream after pos, one update at a time; done once it
// ended, not done (pos.epoch cleared) when a snapshot must be read again.
func (f *Follower) stream(ctx context.Context, l store.StreamLease, pos *cursor) (bool, error) {
	frames, err := f.Source.Events(ctx, l.TaskUID, pos.epoch, pos.seq)
	switch {
	case errors.Is(err, ErrStreamClosed):
		return true, f.end(ctx, l, *pos, store.StreamClosed)
	case errors.Is(err, ErrRunNotFound):
		return true, f.end(ctx, l, *pos, store.StreamNotFound)
	case err != nil:
		return false, err
	}
	defer frames.Close()
	for {
		next, err := frames.Next(ctx)
		if err != nil {
			return false, err
		}
		done, err := f.apply(ctx, l, pos, next)
		if err != nil || done || pos.epoch == "" {
			return done, err
		}
	}
}

// apply writes one frame; done once the stream ended. A reset, or an
// update that does not follow pos, clears pos.epoch.
func (f *Follower) apply(ctx context.Context, l store.StreamLease, pos *cursor, fr Frame) (bool, error) {
	switch fr.Event {
	case contract.SSETranscript, contract.SSEAttempt, contract.SSERun, contract.SSEEnd:
	case contract.SSEReset:
		pos.epoch = ""
		return false, nil
	default: // live, or a name this contract version does not send
		return false, nil
	}
	epoch, seq, ok := splitID(fr.ID)
	if !ok || epoch != pos.epoch || seq != pos.seq+1 {
		pos.epoch = ""
		return false, nil
	}
	u, err := update(fr)
	if err != nil {
		return false, err
	}
	u.Epoch, u.LastSeq, u.SourceDropped = epoch, seq, noDropped
	if err := f.Store.RecordRunStream(ctx, l, u, f.TTL, f.Caps); err != nil {
		return false, err
	}
	pos.seq = seq
	return u.Ended != "", nil
}

// update is the store update of a transcript, attempt, run or end frame,
// less its position.
func update(fr Frame) (store.RunStreamUpdate, error) {
	var u store.RunStreamUpdate
	switch fr.Event {
	case contract.SSETranscript:
		e, err := event(json.RawMessage(fr.Data))
		u.Events = []store.RunEvent{e}
		return u, err
	case contract.SSEAttempt:
		var d struct {
			Attempt json.RawMessage `json:"attempt"`
		}
		if err := json.Unmarshal([]byte(fr.Data), &d); err != nil {
			return u, fmt.Errorf("run attempt update: %w", err)
		}
		a, err := attempt(d.Attempt)
		u.Attempts = []store.RunAttempt{a}
		return u, err
	case contract.SSERun:
		var d struct {
			Run json.RawMessage `json:"run"`
		}
		if err := json.Unmarshal([]byte(fr.Data), &d); err != nil {
			return u, fmt.Errorf("run run update: %w", err)
		}
		if len(d.Run) == 0 || string(d.Run) == "null" {
			return u, errors.New("run run update: no run")
		}
		u.Run = d.Run
		return u, nil
	default: // contract.SSEEnd
		var d struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(fr.Data), &d); err != nil {
			return u, fmt.Errorf("run end: %w", err)
		}
		if d.Reason != store.StreamRunFinished && d.Reason != store.StreamRunDeleted {
			return u, fmt.Errorf("run end: unknown reason %q", d.Reason)
		}
		u.Ended = d.Reason
		return u, nil
	}
}

// splitID splits an update's id, <epoch>:<seq>.
func splitID(id string) (string, int64, bool) {
	epoch, s, ok := strings.Cut(id, ":")
	if !ok || epoch == "" {
		return "", 0, false
	}
	seq, err := strconv.ParseInt(s, 10, 64)
	return epoch, seq, err == nil && seq > 0
}

// event reads the fields a stored event is keyed by.
func event(raw json.RawMessage) (store.RunEvent, error) {
	var h struct {
		ID      string `json:"id"`
		Attempt string `json:"attempt"`
		Kind    string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return store.RunEvent{}, fmt.Errorf("run event: %w", err)
	}
	if h.ID == "" || h.Kind == "" {
		return store.RunEvent{}, errors.New("run event: no id or kind")
	}
	return store.RunEvent{ID: h.ID, Kind: h.Kind, Attempt: h.Attempt, Body: raw}, nil
}

// attempt reads an attempt's id.
func attempt(raw json.RawMessage) (store.RunAttempt, error) {
	var h struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return store.RunAttempt{}, fmt.Errorf("run attempt: %w", err)
	}
	if h.ID == "" {
		return store.RunAttempt{}, errors.New("run attempt: no id")
	}
	return store.RunAttempt{ID: h.ID, Body: raw}, nil
}
