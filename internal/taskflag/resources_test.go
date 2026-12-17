package taskflag

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/worker"
)

// fakeResources is a store of task rows' choices by Vikunja task id,
// recording each write; a task it lacks has no row, which reads none.
type fakeResources struct {
	rows       map[int64]route.Resources
	superseded bool
	err        error
	targets    []string
	keys       []string
}

func (f *fakeResources) SetResources(_ context.Context, target, key string, id int64, r route.Resources) (bool, error) {
	f.targets, f.keys = append(f.targets, target), append(f.keys, key)
	if f.err != nil || f.superseded {
		return f.superseded, f.err
	}
	if _, ok := f.rows[id]; ok {
		f.rows[id] = r
	}
	return false, nil
}

func (f *fakeResources) TaskResources(_ context.Context, id int64) (route.Resources, error) {
	return f.rows[id], f.err
}

// resourcesSet is task id's set-resources action keyed by the command k
// carrying detail.
func resourcesSet(id int64, detail string) action.Action {
	a := action.New(action.SetResources, action.Task(id), "")
	a.Key += ":k"
	a.Detail = detail
	return a
}

// TestResourcesSetterWrites: Execute writes the action's choices under
// its target and key, and Recover reports them applied once the row has
// them; "" clears a choice.
func TestResourcesSetterWrites(t *testing.T) {
	f := &fakeResources{rows: map[int64]route.Resources{7: {Cores: "cores-2", Memory: "8Gi"}}}
	c := ResourcesSetter{Store: f}
	ctx := context.Background()
	a := resourcesSet(7, `{"cores":"cores-8","memory":""}`)
	if applied, err := c.Recover(ctx, a); applied || err != nil {
		t.Fatalf("Recover before the write = %v, %v; want false", applied, err)
	}
	if err := c.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := (route.Resources{Cores: "cores-8"}); f.rows[7] != want {
		t.Errorf("row %+v, want %+v", f.rows[7], want)
	}
	if len(f.targets) != 1 || f.targets[0] != "task/7" || f.keys[0] != "set-resources:task/7:k" {
		t.Errorf("wrote %v %v, want the action's target and key", f.targets, f.keys)
	}
	if applied, err := c.Recover(ctx, a); !applied || err != nil {
		t.Errorf("Recover after the write = %v, %v; want true", applied, err)
	}
}

// TestResourcesSetterWithoutRow: a task without a row reads no choices,
// so an action clearing both is applied, and one naming a choice writes
// nothing and is done.
func TestResourcesSetterWithoutRow(t *testing.T) {
	f := &fakeResources{rows: map[int64]route.Resources{}}
	c := ResourcesSetter{Store: f}
	ctx := context.Background()
	if applied, err := c.Recover(ctx, resourcesSet(9, `{"cores":"","memory":""}`)); !applied || err != nil {
		t.Errorf("Recover of none = %v, %v; want true", applied, err)
	}
	if err := c.Execute(ctx, resourcesSet(9, `{"cores":"cores-8","memory":""}`)); err != nil {
		t.Errorf("Execute = %v, want done", err)
	}
	if len(f.rows) != 0 {
		t.Errorf("rows %+v, want none", f.rows)
	}
}

// TestResourcesSetterSuperseded: a superseded action is done, its row
// left as the later one makes it.
func TestResourcesSetterSuperseded(t *testing.T) {
	f := &fakeResources{rows: map[int64]route.Resources{7: {Cores: "cores-2"}}, superseded: true}
	if err := (ResourcesSetter{Store: f}).Execute(context.Background(), resourcesSet(7, `{"cores":"cores-8","memory":""}`)); err != nil {
		t.Fatal(err)
	}
	if want := (route.Resources{Cores: "cores-2"}); f.rows[7] != want {
		t.Errorf("row %+v, want %+v", f.rows[7], want)
	}
}

// TestResourcesSetterStoreFails: a store failure is retried, not
// permanent.
func TestResourcesSetterStoreFails(t *testing.T) {
	boom := errors.New("boom")
	c := ResourcesSetter{Store: &fakeResources{rows: map[int64]route.Resources{}, err: boom}}
	a := resourcesSet(7, `{"cores":"","memory":""}`)
	if err := c.Execute(context.Background(), a); !errors.Is(err, boom) || worker.IsPermanent(err) {
		t.Errorf("Execute = %v, want boom, retryable", err)
	}
	if _, err := c.Recover(context.Background(), a); !errors.Is(err, boom) {
		t.Errorf("Recover = %v, want boom", err)
	}
}

// TestResourcesSetterRefusesOtherActions: an action that is no
// set-resources of a task fails permanently, untouched.
func TestResourcesSetterRefusesOtherActions(t *testing.T) {
	f := &fakeResources{rows: map[int64]route.Resources{}}
	c := ResourcesSetter{Store: f}
	project := action.New(action.SetResources, action.TaskProject(3), "")
	project.Detail = `{"cores":"","memory":""}`
	other := resourcesSet(7, `{"cores":"","memory":""}`)
	other.Kind = action.SetAgent
	for name, a := range map[string]action.Action{
		"project target": project,
		"no task id":     {Kind: action.SetResources, Target: "task/x", Detail: `{}`},
		"bad detail":     resourcesSet(7, `not json`),
		"other kind":     other,
	} {
		if err := c.Execute(context.Background(), a); !worker.IsPermanent(err) {
			t.Errorf("%s: Execute = %v, want permanent", name, err)
		}
		if _, err := c.Recover(context.Background(), a); !worker.IsPermanent(err) {
			t.Errorf("%s: Recover = %v, want permanent", name, err)
		}
	}
	if len(f.targets) != 0 {
		t.Errorf("wrote %v, want nothing", f.targets)
	}
	// The text differs from the previous release's "not a resources set",
	// which the task_provider migration's trigger refuses to dead-letter.
	want := `permanent: malformed resources set: set-resources task/7 "not json"`
	if err := c.Execute(context.Background(), resourcesSet(7, `not json`)); err == nil || err.Error() != want {
		t.Errorf("bad detail: %v, want %q", err, want)
	}
}
