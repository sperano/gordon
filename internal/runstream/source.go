// Package runstream reads each run's output from its pods (the Kelos
// Task's agent container logs, parsed by the runner adapters of
// internal/podlog) as a snapshot, then a stream of updates (the
// lucarne.transcript/v1 documents, internal/podlog/contract), and writes
// it to the store as it flows, so a finished run stays readable after
// Kelos deletes its Task.
package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/podlog/contract"
	"github.com/sperano/gordon/internal/podlog/kube"
	podstream "github.com/sperano/gordon/internal/podlog/stream"
)

// ErrRunNotFound is a run the source does not know (its Task is gone, or
// it never was), ErrStreamClosed a cursor at or after the run's end.
var (
	ErrRunNotFound  = errors.New("run events: run not found")
	ErrStreamClosed = errors.New("run events: stream closed")
)

// errStreamEnded is a stream that stopped without its end update: the
// hub stopped following the run.
var errStreamEnded = errors.New("run events: stream ended without its end update")

// Snapshot is a run's state and retained events, each kept as encoded.
type Snapshot struct {
	Run      json.RawMessage   `json:"run"`
	Attempts []json.RawMessage `json:"attempts"`
	Events   []json.RawMessage `json:"events"`
	Stream   struct {
		Epoch         string `json:"epoch"`
		LastSeq       int64  `json:"lastSeq"`
		DroppedEvents int64  `json:"droppedEvents"`
	} `json:"stream"`
}

// Frame is one update of a run's stream: its event name (contract.SSE*),
// its id (<epoch>:<seq>, empty for a reset or live) and its JSON data.
type Frame struct {
	Event, ID, Data string
}

// Frames are a run's updates after a cursor, in order.
type Frames interface {
	// Next waits for the next update: errStreamEnded once none will
	// come, ctx's error once it ended.
	Next(ctx context.Context) (Frame, error)
	Close()
}

// Source reads runs: their snapshot and their stream after a cursor.
type Source interface {
	Snapshot(ctx context.Context, uid string) (Snapshot, error)
	Events(ctx context.Context, uid, epoch string, seq int64) (Frames, error)
}

// Pods reads one cluster and namespace's runs from their pods, through a
// hub that follows each run read: *podstream.Hub.
type Pods struct {
	Hub *podstream.Hub
	// Cluster and Namespace are the run keys' first two parts.
	Cluster, Namespace string
}

func (p *Pods) key(uid string) contract.RunKey {
	return contract.RunKey{Cluster: p.Cluster, Namespace: p.Namespace, TaskUID: uid}
}

// Snapshot reads a run's snapshot.
func (p *Pods) Snapshot(ctx context.Context, uid string) (Snapshot, error) {
	b, err := p.Hub.Snapshot(ctx, p.key(uid))
	if err != nil {
		return Snapshot{}, runError(err)
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return Snapshot{}, fmt.Errorf("run snapshot: %w", err)
	}
	return s, nil
}

// Events opens a run's stream after the cursor (epoch and seq); the
// caller closes it.
func (p *Pods) Events(ctx context.Context, uid, epoch string, seq int64) (Frames, error) {
	sub, err := p.Hub.Subscribe(ctx, p.key(uid), podstream.Cursor{Epoch: epoch, Seq: seq}.String())
	if err != nil {
		return nil, runError(err)
	}
	if sub.Finished {
		return nil, ErrStreamClosed
	}
	return &subscription{sub: sub}, nil
}

// runError is ErrRunNotFound for a run the cluster does not hold, and err
// otherwise.
func runError(err error) error {
	if errors.Is(err, kube.ErrRunNotFound) {
		return fmt.Errorf("%w: %w", ErrRunNotFound, err)
	}
	return err
}

// subscription reads a hub subscription: its reset, or its replay then
// its updates, until it is done.
type subscription struct {
	sub    *podstream.Subscription
	replay int
	reset  bool
}

func frameOf(u *podstream.Update) Frame { return Frame{Event: u.Event, ID: u.ID, Data: string(u.Data)} }

func (s *subscription) Next(ctx context.Context) (Frame, error) {
	if s.sub.Reset != nil {
		if s.reset {
			return Frame{}, errStreamEnded
		}
		s.reset = true
		return frameOf(s.sub.Reset), nil
	}
	if s.replay < len(s.sub.Replay) {
		s.replay++
		return frameOf(s.sub.Replay[s.replay-1]), nil
	}
	// Done first: a follower too slow gets its reset, never an update
	// queued after it fell behind.
	select {
	case <-s.sub.Done():
		return s.done()
	default:
	}
	select {
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-s.sub.Done():
		return s.done()
	case u := <-s.sub.Updates():
		return frameOf(u), nil
	}
}

// done is the reset a subscription ended with, or errStreamEnded.
func (s *subscription) done() (Frame, error) {
	if reset := s.sub.Err(); reset != nil && !s.reset {
		s.reset = true
		return frameOf(reset), nil
	}
	return Frame{}, errStreamEnded
}

func (s *subscription) Close() { s.sub.Close() }
