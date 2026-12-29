package restart

import (
	"context"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// The model and image of claude-opus when its run stopped, and the
// routing's current ones.
const (
	stoppedModel = "claude-opus-retired"
	stoppedImage = "ericsperano/kelos-claude-code:retired"
	currentModel = "claude-opus-current"
	currentImage = "ericsperano/kelos-claude-code:current"
)

// TestRestartTakesTheCurrentPins: a limit stop of a run built before its
// variant's model and image changed restarts on the current ones.
func TestRestartTakesTheCurrentPins(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
	task := stopTask(name, 9, implLabels("5"), "2026-11-20T08:00:00Z", now.Add(-time.Hour))
	task.Spec.Worker = &kelos.Worker{Type: "claude-code", Model: stoppedModel, Image: stoppedImage}
	r, _ := reaper(st, []kelos.Task{task})
	v := r.Config.Variants["claude-opus"]
	v.Model = currentModel
	r.Config.Variants["claude-opus"] = v
	runner := r.Config.Runners["claude-code"]
	runner.Image = currentImage
	r.Config.Runners["claude-code"] = runner
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].restart == nil {
		t.Fatalf("decisions %+v", st.decisions)
	}
	rn := st.decisions[0].restart
	if w := rn.Task.Spec.Worker; w.Model != currentModel || w.Image != currentImage {
		t.Errorf("worker model %q image %q, want %q %q", w.Model, w.Image, currentModel, currentImage)
	}
	if rn.Profile.Model != currentModel || rn.Profile.Image != currentImage {
		t.Errorf("profile model %q image %q", rn.Profile.Model, rn.Profile.Image)
	}
}
