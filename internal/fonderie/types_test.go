package fonderie

import (
	"slices"
	"testing"
	"time"
)

func TestDecodeSnapshotFile(t *testing.T) {
	t.Parallel()
	snap, err := DecodeSnapshot(readSnapshotFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Builders) != 2 || snap.Builders[1].State != "unreachable" ||
		snap.Builders[1].Error != "context deadline exceeded" || snap.Builders[0].Workers != 1 {
		t.Errorf("builders %+v", snap.Builders)
	}
	q := snap.Queues[0]
	if q.Image != "puckdb" || q.Environment != "hollingsworth" || q.Running == nil ||
		q.Running.ID != "20261128-120000-ab12" || q.Running.State != "running" {
		t.Fatalf("queue %+v", q)
	}
	p := q.Pending[0]
	notBefore := time.Date(2026, 11, 28, 12, 6, 0, 0, time.UTC)
	if p.Kind != "branch-head" || p.Reason != "missing required checks: ci" || p.NotBefore == nil ||
		!p.NotBefore.Equal(notBefore) || !slices.Equal(p.MergedIDs, []string{"push-0011223344aa-a1b2c3"}) {
		t.Errorf("pending %+v", p)
	}
	f := q.Finished[1]
	if f.Attempt != 2 || string(f.Result) != `{"status":"published"}` || q.Finished[0].CancelledBy != "eric" {
		t.Errorf("finished %+v", q.Finished)
	}
	idle := snap.Queues[1]
	if idle.Running != nil || idle.Pending == nil || len(idle.Pending) != 0 {
		t.Errorf("idle queue %+v", idle)
	}
}

func TestDecodeSnapshotWithoutBuilders(t *testing.T) {
	t.Parallel()
	snap, err := DecodeSnapshot([]byte(`{"generatedAt":"2026-11-28T12:00:00Z","queues":[]}`))
	if err != nil || snap.Builders != nil || snap.Queues == nil {
		t.Errorf("DecodeSnapshot = %+v, %v; want no builders and an empty queue list", snap, err)
	}
}

func TestDecodeSnapshotRefuses(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`{"generatedAt":"2026-11-28T12:00:00Z"}`, `{"queues":null}`, `[]`, `{"queues":`} {
		if _, err := DecodeSnapshot([]byte(in)); err == nil {
			t.Errorf("DecodeSnapshot(%s) accepted", in)
		}
	}
	if _, err := DecodeSnapshot([]byte(`{"queues":null}`)); err != errNoQueues {
		t.Errorf("null queues: err = %v, want errNoQueues", err)
	}
}
