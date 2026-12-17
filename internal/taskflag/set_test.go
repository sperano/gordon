package taskflag

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// fakeFlags is a store of fix-suggestions flags by Vikunja task id; a
// task it lacks has no row.
type fakeFlags struct {
	on     map[int64]bool
	err    error
	writes int
}

func (f *fakeFlags) SetFixSuggestions(_ context.Context, id int64, on bool) error {
	f.writes++
	if f.err != nil {
		return f.err
	}
	if _, ok := f.on[id]; !ok {
		return store.ErrNoTaskRow
	}
	f.on[id] = on
	return nil
}

func (f *fakeFlags) FixSuggestions(_ context.Context, id int64) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	on, ok := f.on[id]
	if !ok {
		return false, store.ErrNoTaskRow
	}
	return on, nil
}

func setAction(id int64, value string) action.Action {
	return action.New(action.SetFixSuggestions, action.Task(id), value)
}

func TestSetTurnsTheFlagOffAndOn(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{7: true}}
	c := SuggestionsSetter{Store: f}
	ctx := context.Background()
	for _, v := range []struct {
		value string
		on    bool
	}{{action.FlagOff, false}, {action.FlagOff, false}, {action.FlagOn, true}} {
		if applied, err := c.Recover(ctx, setAction(7, v.value)); applied != (f.on[7] == v.on) || err != nil {
			t.Fatalf("Recover(%s) before the write = %v, %v", v.value, applied, err)
		}
		if err := c.Execute(ctx, setAction(7, v.value)); err != nil || f.on[7] != v.on {
			t.Fatalf("Execute(%s) = %v, flag %v", v.value, err, f.on[7])
		}
		if applied, err := c.Recover(ctx, setAction(7, v.value)); !applied || err != nil {
			t.Fatalf("Recover(%s) after the write = %v, %v; want applied", v.value, applied, err)
		}
	}
}

// TestSetWithoutARowIsANoOp: a task without a row has no flag: the
// write is done, never retried, and its recovery finds it applied.
func TestSetWithoutARowIsANoOp(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{}}
	c := SuggestionsSetter{Store: f}
	ctx := context.Background()
	if err := c.Execute(ctx, setAction(8, action.FlagOff)); err != nil {
		t.Fatalf("Execute = %v, want a no-op", err)
	}
	if applied, err := c.Recover(ctx, setAction(8, action.FlagOff)); !applied || err != nil {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
	down := errors.New("down")
	f.err = down
	if err := c.Execute(ctx, setAction(8, action.FlagOff)); !errors.Is(err, down) {
		t.Fatalf("Execute on a store failure = %v; want the failure, retried", err)
	}
	if applied, err := c.Recover(ctx, setAction(8, action.FlagOff)); applied || !errors.Is(err, down) {
		t.Fatalf("Recover on a store failure = %v, %v; want the failure", applied, err)
	}
}

func TestSetRefusesOtherActions(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{7: true}}
	c := SuggestionsSetter{Store: f}
	for _, a := range []action.Action{
		action.New(action.RemoveLabel, action.Task(7), action.FlagOff),
		action.New(action.SetFixSuggestions, action.PullRequest("o/r", 7), action.FlagOff),
		action.New(action.SetFixSuggestions, action.Target("task/x"), action.FlagOff),
		action.New(action.SetFixSuggestions, action.Target("task/0"), action.FlagOff),
		action.New(action.SetFixSuggestions, action.Target("vikunja/task/7"), action.FlagOn),
		action.New(action.SetFixSuggestions, action.Task(7), ""),
		action.New(action.SetFixSuggestions, action.Task(7), "maybe"),
	} {
		// Permanent: the outbox never retries a malformed action.
		if err := c.Execute(context.Background(), a); !worker.IsPermanent(err) {
			t.Errorf("Execute(%s) = %v, want a permanent error", a.Key, err)
		}
		if _, err := c.Recover(context.Background(), a); !worker.IsPermanent(err) {
			t.Errorf("Recover(%s) = %v, want a permanent error", a.Key, err)
		}
	}
	if f.writes != 0 {
		t.Errorf("%d writes, want none", f.writes)
	}
	// The text differs from the previous release's "not a fix-suggestions
	// set", which the task_provider migration's trigger refuses to
	// dead-letter.
	want := `permanent: malformed fix-suggestions set: set-fix-suggestions task/7 "maybe"`
	if err := c.Execute(context.Background(), action.New(action.SetFixSuggestions, action.Task(7), "maybe")); err == nil ||
		err.Error() != want {
		t.Errorf("bad value: %v, want %q", err, want)
	}
}
