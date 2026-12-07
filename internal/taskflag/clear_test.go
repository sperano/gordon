package taskflag

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
)

// fakeFlags is a store of fix-suggestions flags by Vikunja task id; a
// task it lacks has no row.
type fakeFlags struct {
	on     map[int64]bool
	err    error
	writes int
}

func (f *fakeFlags) ClearFixSuggestions(_ context.Context, id int64) error {
	f.writes++
	if f.err != nil {
		return f.err
	}
	if _, ok := f.on[id]; !ok {
		return store.ErrNoTaskRow
	}
	f.on[id] = false
	return nil
}

func (f *fakeFlags) FixSuggestionsCleared(_ context.Context, id int64) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	on, ok := f.on[id]
	if !ok {
		return false, store.ErrNoTaskRow
	}
	return !on, nil
}

func clearAction(id int64) action.Action {
	return action.New(action.ClearFixSuggestions, action.VikunjaTask(id), "")
}

func TestClearTurnsTheFlagOffOnce(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{7: true}}
	c := SuggestionsClearer{Store: f}
	ctx := context.Background()
	if applied, err := c.Recover(ctx, clearAction(7)); applied || err != nil {
		t.Fatalf("Recover before the write = %v, %v; want not applied", applied, err)
	}
	if err := c.Execute(ctx, clearAction(7)); err != nil || f.on[7] {
		t.Fatalf("Execute = %v, flag %v; want off", err, f.on[7])
	}
	if applied, err := c.Recover(ctx, clearAction(7)); !applied || err != nil {
		t.Fatalf("Recover after the write = %v, %v; want applied", applied, err)
	}
}

func TestClearWithoutARow(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{}}
	c := SuggestionsClearer{Store: f}
	ctx := context.Background()
	if err := c.Execute(ctx, clearAction(8)); !errors.Is(err, store.ErrNoTaskRow) {
		t.Fatalf("Execute = %v, want ErrNoTaskRow, retried", err)
	}
	if applied, err := c.Recover(ctx, clearAction(8)); applied || err != nil {
		t.Fatalf("Recover = %v, %v; want nothing applied", applied, err)
	}
	down := errors.New("down")
	f.err = down
	if applied, err := c.Recover(ctx, clearAction(8)); applied || !errors.Is(err, down) {
		t.Fatalf("Recover on a store failure = %v, %v; want the failure", applied, err)
	}
}

func TestClearRefusesOtherActions(t *testing.T) {
	f := &fakeFlags{on: map[int64]bool{7: true}}
	c := SuggestionsClearer{Store: f}
	for _, a := range []action.Action{
		action.New(action.RemoveLabel, action.VikunjaTask(7), "x"),
		action.New(action.ClearFixSuggestions, action.PullRequest("o/r", 7), ""),
		action.New(action.ClearFixSuggestions, action.Target("vikunja/task/x"), ""),
		action.New(action.ClearFixSuggestions, action.Target("vikunja/task/0"), ""),
	} {
		if err := c.Execute(context.Background(), a); err == nil {
			t.Errorf("Execute(%s) wrote", a.Key)
		}
	}
	if f.writes != 0 {
		t.Errorf("%d writes, want none", f.writes)
	}
}
