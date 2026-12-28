package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestCreateTaskQueuesItsPlanNow: a plan-now task's creation queues its
// planning request, its text the description, under the plan-now key.
func TestCreateTaskQueuesItsPlanNow(t *testing.T) {
	_, ex, _, starts := typedWorld(t)
	spec := typedSpec()
	spec.Then, spec.Message, spec.Description = route.ThenPlanNow, "let's translate gordon to italian",
		"<p>let's translate gordon to italian</p>"
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	const body = `{"key":"gordon-plan-now","task":5000,"command":"plan-now","text":"let's translate gordon to italian"}`
	if len(starts.queued) != 1 || string(starts.queued[0].Body) != body ||
		starts.queued[0].Headers[store.SyntheticHeader] != store.SyntheticNewTask ||
		starts.queued[0].DeliveryKey != "command/task/5000/gordon-plan-now" {
		t.Fatalf("queued %+v, want %s", starts.queued, body)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover with the request queued = %v, %v; want applied", applied, err)
	}
}
