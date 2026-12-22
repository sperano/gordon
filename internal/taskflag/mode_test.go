package taskflag

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// modeRow is a task row's mode and ops target.
type modeRow struct {
	mode   store.TaskMode
	target string
}

// fakeModes is a store of task rows' modes by Gordon id, recording each
// write; a task it lacks has no row (store.ErrNoTaskRow).
type fakeModes struct {
	rows       map[int64]modeRow
	superseded bool
	err        error
	targets    []string
	keys       []string
}

func (f *fakeModes) SetTaskMode(_ context.Context, target, key string, id int64, mode store.TaskMode,
	opsTarget string) (bool, error) {
	f.targets, f.keys = append(f.targets, target), append(f.keys, key)
	if f.err != nil || f.superseded {
		return f.superseded, f.err
	}
	if _, ok := f.rows[id]; ok {
		f.rows[id] = modeRow{mode, opsTarget}
	}
	return false, nil
}

func (f *fakeModes) TaskModeOf(_ context.Context, id int64) (store.TaskMode, string, error) {
	if f.err != nil {
		return "", "", f.err
	}
	r, ok := f.rows[id]
	if !ok {
		return "", "", store.ErrNoTaskRow
	}
	return r.mode, r.target, nil
}

// modeSet is task id's set-mode action of value, keyed by the command k.
func modeSet(id int64, value string) action.Action {
	a := action.New(action.SetMode, action.Task(id), value)
	a.Key += ":k"
	return a
}

// TestModeSetterWrites: Execute writes the action's mode and target
// under its target and key, and Recover reports them applied once the
// row has both.
func TestModeSetterWrites(t *testing.T) {
	for _, c := range []struct {
		value string
		from  modeRow
		want  modeRow
	}{
		{"ops:aws", modeRow{store.ModeDo, ""}, modeRow{store.ModeOps, "aws"}},
		{"ops:ansible", modeRow{store.ModeOps, "cluster"}, modeRow{store.ModeOps, "ansible"}},
		{"do", modeRow{store.ModeOps, "cluster"}, modeRow{store.ModeDo, ""}},
	} {
		t.Run(c.value, func(t *testing.T) {
			f := &fakeModes{rows: map[int64]modeRow{7: c.from}}
			s, ctx := ModeSetter{Store: f}, context.Background()
			a := modeSet(7, c.value)
			if applied, err := s.Recover(ctx, a); applied || err != nil {
				t.Fatalf("Recover before the write = %v, %v; want false", applied, err)
			}
			if err := s.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if f.rows[7] != c.want {
				t.Errorf("row %+v, want %+v", f.rows[7], c.want)
			}
			if len(f.targets) != 1 || f.targets[0] != "task/7" || f.keys[0] != "set-mode:task/7:"+c.value+":k" {
				t.Errorf("wrote %v %v, want the action's target and key", f.targets, f.keys)
			}
			if applied, err := s.Recover(ctx, a); !applied || err != nil {
				t.Errorf("Recover after the write = %v, %v; want true", applied, err)
			}
		})
	}
}

// TestModeSetterWithoutRow: a task without a row has nothing to write:
// the action is applied.
func TestModeSetterWithoutRow(t *testing.T) {
	s := ModeSetter{Store: &fakeModes{rows: map[int64]modeRow{}}}
	if applied, err := s.Recover(context.Background(), modeSet(9, "ops:aws")); !applied || err != nil {
		t.Errorf("Recover = %v, %v; want true", applied, err)
	}
}

// TestModeSetterErrors: a store failure is returned for a retry, and a
// malformed action fails for good.
func TestModeSetterErrors(t *testing.T) {
	boom := errors.New("boom")
	s, ctx := ModeSetter{Store: &fakeModes{rows: map[int64]modeRow{7: {}}, err: boom}}, context.Background()
	if err := s.Execute(ctx, modeSet(7, "do")); !errors.Is(err, boom) {
		t.Errorf("Execute = %v, want boom", err)
	}
	if _, err := s.Recover(ctx, modeSet(7, "do")); !errors.Is(err, boom) {
		t.Errorf("Recover = %v, want boom", err)
	}
	wrongKind := modeSet(7, "do")
	wrongKind.Kind = action.SetAgent
	for name, a := range map[string]action.Action{
		"no target":      modeSet(7, "ops"),
		"unknown target": modeSet(7, "ops:prod"),
		"do with target": modeSet(7, "do:aws"),
		"ask":            modeSet(7, "ask"),
		"bad task":       {Kind: action.SetMode, Target: "task/x", Value: "do"},
		"wrong kind":     wrongKind,
	} {
		if err := s.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Errorf("%s: Execute = %v, want a permanent error", name, err)
		}
	}
}

// TestModeSetterSuperseded: a set-mode a later one supersedes succeeds
// without writing, so the owner's last command wins; Recover reports it
// unapplied, and its retry is superseded again.
func TestModeSetterSuperseded(t *testing.T) {
	f := &fakeModes{rows: map[int64]modeRow{7: {store.ModeOps, "cluster"}}, superseded: true}
	s, ctx := ModeSetter{Store: f}, context.Background()
	a := modeSet(7, "ops:aws")
	if err := s.Execute(ctx, a); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if want := (modeRow{store.ModeOps, "cluster"}); f.rows[7] != want {
		t.Errorf("row %+v, want %+v unchanged", f.rows[7], want)
	}
	if len(f.keys) != 1 || f.keys[0] != "set-mode:task/7:ops:aws:k" {
		t.Errorf("asked with keys %v, want the action's", f.keys)
	}
	if applied, err := s.Recover(ctx, a); applied || err != nil {
		t.Errorf("Recover = %v, %v; want false", applied, err)
	}
}
