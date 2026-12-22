package taskflag

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
)

// fakeAccounts is a store of task rows' account choices by Gordon id,
// recording each write; a task it lacks has no row, which reads none.
type fakeAccounts struct {
	rows       map[int64]string
	superseded bool
	err        error
	targets    []string
	keys       []string
}

func (f *fakeAccounts) SetAccount(_ context.Context, target, key string, id int64, account string) (bool, error) {
	f.targets, f.keys = append(f.targets, target), append(f.keys, key)
	if f.err != nil || f.superseded {
		return f.superseded, f.err
	}
	if _, ok := f.rows[id]; ok {
		f.rows[id] = account
	}
	return false, nil
}

func (f *fakeAccounts) TaskAccount(_ context.Context, id int64) (string, error) {
	return f.rows[id], f.err
}

// accountSet is task id's set-account action of account keyed by the
// command k.
func accountSet(id int64, account string) action.Action {
	a := action.New(action.SetAccount, action.Task(id), account)
	a.Key += ":k"
	return a
}

// TestAccountSetterWrites: Execute writes the action's account under its
// target and key, Recover reports it applied once the row has it, and ""
// clears the choice.
func TestAccountSetterWrites(t *testing.T) {
	f := &fakeAccounts{rows: map[int64]string{7: "primary"}}
	c := AccountSetter{Store: f}
	ctx := context.Background()
	a := accountSet(7, "secondary")
	if applied, err := c.Recover(ctx, a); applied || err != nil {
		t.Fatalf("Recover before the write = %v, %v; want false", applied, err)
	}
	if err := c.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if f.rows[7] != "secondary" || len(f.targets) != 1 || f.targets[0] != "task/7" ||
		f.keys[0] != "set-account:task/7:secondary:k" {
		t.Errorf("row %q, wrote %v %v; want secondary under the action's target and key", f.rows[7], f.targets, f.keys)
	}
	if applied, err := c.Recover(ctx, a); !applied || err != nil {
		t.Errorf("Recover after the write = %v, %v; want true", applied, err)
	}
	if err := c.Execute(ctx, accountSet(7, "")); err != nil || f.rows[7] != "" {
		t.Errorf("clearing: %v, row %q; want none", err, f.rows[7])
	}
}

// TestAccountSetterSupersededAndWithoutRow: a superseded action and one
// on a task without a row are done, writing nothing.
func TestAccountSetterSupersededAndWithoutRow(t *testing.T) {
	f := &fakeAccounts{rows: map[int64]string{7: "primary"}, superseded: true}
	if err := (AccountSetter{Store: f}).Execute(context.Background(), accountSet(7, "secondary")); err != nil ||
		f.rows[7] != "primary" {
		t.Errorf("superseded: %v, row %q; want done, primary", err, f.rows[7])
	}
	f = &fakeAccounts{rows: map[int64]string{}}
	if err := (AccountSetter{Store: f}).Execute(context.Background(), accountSet(9, "primary")); err != nil || len(f.rows) != 0 {
		t.Errorf("no row: %v, rows %v; want done, none", err, f.rows)
	}
}

// TestAccountSetterStoreFails: a store failure is retried, not permanent.
func TestAccountSetterStoreFails(t *testing.T) {
	boom := errors.New("boom")
	c := AccountSetter{Store: &fakeAccounts{rows: map[int64]string{}, err: boom}}
	a := accountSet(7, "primary")
	if err := c.Execute(context.Background(), a); !errors.Is(err, boom) || outcome.IsPermanent(err) {
		t.Errorf("Execute = %v, want boom, retryable", err)
	}
	if _, err := c.Recover(context.Background(), a); !errors.Is(err, boom) {
		t.Errorf("Recover = %v, want boom", err)
	}
}

// TestAccountSetterRefusesOtherActions: an action that is no set-account
// of a task fails permanently, untouched.
func TestAccountSetterRefusesOtherActions(t *testing.T) {
	f := &fakeAccounts{rows: map[int64]string{}}
	c := AccountSetter{Store: f}
	other := accountSet(7, "primary")
	other.Kind = action.SetAgent
	for name, a := range map[string]action.Action{
		"project target": action.New(action.SetAccount, action.TaskProject(3), "primary"),
		"no task id":     {Kind: action.SetAccount, Target: "task/x", Value: "primary"},
		"other kind":     other,
	} {
		if err := c.Execute(context.Background(), a); !outcome.IsPermanent(err) {
			t.Errorf("%s: Execute = %v, want permanent", name, err)
		}
		if _, err := c.Recover(context.Background(), a); !outcome.IsPermanent(err) {
			t.Errorf("%s: Recover = %v, want permanent", name, err)
		}
	}
	if len(f.targets) != 0 {
		t.Errorf("wrote %v, want nothing", f.targets)
	}
	want := `permanent: malformed account set: set-agent task/7 "primary"`
	if err := c.Execute(context.Background(), other); err == nil || err.Error() != want {
		t.Errorf("other kind: %v, want %q", err, want)
	}
}

// TestResourcesRecoverIgnoresTheAccount: a row with an account choice has
// a set-resources' cores and memory applied all the same.
func TestResourcesRecoverIgnoresTheAccount(t *testing.T) {
	f := &fakeResources{rows: map[int64]route.Resources{7: {Cores: "cores-8", Memory: "16Gi", Account: "primary"}}}
	applied, err := (ResourcesSetter{Store: f}).Recover(context.Background(), resourcesSet(7, `{"cores":"cores-8","memory":"16Gi"}`))
	if !applied || err != nil {
		t.Errorf("Recover = %v, %v; want applied", applied, err)
	}
}
