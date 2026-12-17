package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// fakeParents pages its parents by task key, records each read's cursor
// and each queued delivery, and fails a read with err.
type fakeParents struct {
	parents []store.CompleteParent
	afters  []int64
	queued  []store.Delivery
	err     error
}

func (f *fakeParents) CompleteParents(_ context.Context, after int64, limit int) ([]store.CompleteParent, error) {
	f.afters = append(f.afters, after)
	if f.err != nil {
		return nil, f.err
	}
	var out []store.CompleteParent
	for _, p := range f.parents {
		if p.Task > after && len(out) < limit {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeParents) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	f.queued = append(f.queued, ds...)
	return len(ds), nil
}

func sweepConfig() profile.Config {
	return profile.Config{Projects: []profile.Project{{Name: "gordon", VikunjaID: 7}}}
}

func sweep(f *fakeParents) *CompleteParentsSweep {
	return &CompleteParentsSweep{Store: f, Config: sweepConfig(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// TestCompleteParentsSweepQueuesEachParentOnce pins the sweep: one
// synthetic update per complete parent of a configured project (one of
// an unconfigured project is skipped), keyed by the parent alone so a
// second sweep's is the same delivery; once a page comes back short, the
// sweep reads no more.
func TestCompleteParentsSweepQueuesEachParentOnce(t *testing.T) {
	f := &fakeParents{parents: []store.CompleteParent{{Task: 10, Project: "gordon"}, {Task: 11, Project: "elsewhere"}}}
	w := sweep(f)
	for range 2 {
		if err := w.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	want, err := store.TaskUpdate(10, 7, event.Synthetic{Reconcile: CompleteParentsKey})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.queued, []store.Delivery{want}) {
		t.Errorf("queued %+v, want only %+v", f.queued, want)
	}
	if !reflect.DeepEqual(f.afters, []int64{0}) {
		t.Errorf("read after %v, want one read from the start", f.afters)
	}
	again, _ := store.TaskUpdate(10, 7, event.Synthetic{Reconcile: CompleteParentsKey})
	if again.DeliveryKey != want.DeliveryKey {
		t.Errorf("delivery key %q then %q, want one key per parent", want.DeliveryKey, again.DeliveryKey)
	}
}

// TestCompleteParentsSweepPagesByTaskKey pins that a full page leaves
// the sweep going from its last parent on the next pass, so parents left
// open (a plan label, a live run) never hide the ones after them.
func TestCompleteParentsSweepPagesByTaskKey(t *testing.T) {
	f := &fakeParents{}
	for i := range MaxCompleteParents + 1 {
		f.parents = append(f.parents, store.CompleteParent{Task: int64(i + 1), Project: "gordon"})
	}
	w := sweep(f)
	for range 3 {
		if err := w.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []int64{0, MaxCompleteParents}; !reflect.DeepEqual(f.afters, want) {
		t.Errorf("read after %v, want %v", f.afters, want)
	}
	if len(f.queued) != MaxCompleteParents+1 {
		t.Errorf("queued %d, want %d", len(f.queued), MaxCompleteParents+1)
	}
}

// TestCompleteParentsSweepRetriesAFailedRead pins that a failed read is
// returned and the sweep tries again on the next pass.
func TestCompleteParentsSweepRetriesAFailedRead(t *testing.T) {
	boom := errors.New("boom")
	f := &fakeParents{err: boom, parents: []store.CompleteParent{{Task: 10, Project: "gordon"}}}
	w := sweep(f)
	if err := w.Once(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Once = %v, want %v", err, boom)
	}
	f.err = nil
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.queued) != 1 || !reflect.DeepEqual(f.afters, []int64{0, 0}) {
		t.Errorf("queued %d after reads %v, want 1 after two reads from the start", len(f.queued), f.afters)
	}
}
