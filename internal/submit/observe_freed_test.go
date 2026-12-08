package submit

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// freedRuns records the runs the observer says it finished.
type freedRuns struct {
	names []string
	err   error
}

func (f *freedRuns) Freed(_ context.Context, r store.ObservedRun) error {
	f.names = append(f.names, r.Name)
	return f.err
}

// TestObserverTellsAFreedSlotOnce pins the slot wake-up's event: the
// hook hears of a run once, when the observation that finishes it is
// recorded, not while it runs nor when its finished Task is cleaned up;
// a hook that fails leaves the observation recorded.
func TestObserverTellsAFreedSlotOnce(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	freed := &freedRuns{err: errors.New("queue down")}
	o := e.observer()
	o.Freed = freed
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	steps := []string{kelos.PhaseRunning, kelos.PhaseSucceeded, ""}
	for _, phase := range steps {
		if phase == "" {
			e.kelos.Delete(name)
		} else {
			e.kelos.SetPhase(name, phase)
		}
		if err := o.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(freed.names) != 1 || freed.names[0] != name {
		t.Fatalf("freed %v, want %s once", freed.names, name)
	}
	if st, _ := e.run(t, name); st != "finished" {
		t.Fatalf("run %s, want finished despite the hook's failure", st)
	}
}

// TestObserverTellsADeletedRunFreed: an active run whose Task vanished
// frees its slot too.
func TestObserverTellsADeletedRunFreed(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	freed := &freedRuns{}
	o := e.observer()
	o.Freed = freed
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	e.kelos.Delete(name)
	if err := o.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(freed.names) != 1 {
		t.Fatalf("freed %v, want the deleted run", freed.names)
	}
}
