package submit

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
)

// TestCancelDeletesALivePlanTask: a plan run's Task is cancelled with its
// task's others, a review Task and another task's plan Task are not.
func TestCancelDeletesALivePlanTask(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	for _, tk := range []kelos.Task{
		agentTask("grdn-5-gordon-plan-abcd1234", "5", "", kelos.PhaseRunning),
		agentTask("grdn-5-gordon-challenger-4-01234567", "5", "", kelos.PhaseRunning),
		agentTask("grdn-15-gordon-plan-abcd1234", "15", "", kelos.PhaseRunning),
	} {
		e.kelos.Put(tk)
	}
	c := &Canceller{Store: e.store, Kelos: e.api}
	if err := c.Execute(ctx, cancelOf("5")); err != nil {
		t.Fatal(err)
	}
	want := []string{"grdn-5-gordon-plan-abcd1234"}
	if got := e.kelos.Deletes(); !slices.Equal(got, want) {
		t.Fatalf("deleted %v, want %v", got, want)
	}
}
