package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestCreateTaskQueuesItsAskFirst: an ask-first task's creation queues
// its text as an ask under the ask-first key, never the first-message
// key a plain sent task's ask takes.
func TestCreateTaskQueuesItsAskFirst(t *testing.T) {
	_, ex, _, starts := typedWorld(t)
	spec := typedSpec()
	spec.Then, spec.Message, spec.Description = route.ThenAskFirst, "let's translate gordon to italian",
		"<p>let's translate gordon to italian</p>"
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	const body = `{"key":"gordon-ask-first","task":5000,"command":"ask","text":"let's translate gordon to italian"}`
	if len(starts.queued) != 1 || string(starts.queued[0].Body) != body ||
		starts.queued[0].Headers[store.SyntheticHeader] != store.SyntheticNewTask ||
		starts.queued[0].DeliveryKey != "command/task/5000/gordon-ask-first" {
		t.Fatalf("queued %+v, want %s", starts.queued, body)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover with the ask queued = %v, %v; want applied", applied, err)
	}
}
