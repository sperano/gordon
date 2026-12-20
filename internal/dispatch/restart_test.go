package dispatch_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// restartInbox is the inbox row of the restart command whose decision
// these tests prepare; failedInbox the failed run's.
const (
	restartInbox = 90
	failedInbox  = "41"
)

// failedTask is a failed run's stored Task: its generation's marks, a
// correlation annotation, an annotation no restart keeps, and its pod's
// generation label.
func failedTask() kelos.Task {
	return kelos.Task{
		Metadata: kelos.Metadata{Name: "grdn-5-sillage-impl-opus", UID: "u1",
			Labels: map[string]string{"kelos.dev/task": "5"},
			Annotations: map[string]string{dispatch.InboxAnnotation: failedInbox, "task.spe.quebec/correlation": "c",
				dispatch.VersionAnnotation: "v1/v2", "example.com/other": "x"}},
		Spec: kelos.Spec{Prompt: "the same prompt", Branch: "kelos/task-5",
			Worker: &kelos.Worker{Type: "claude-code", Model: "opus", Effort: "high",
				AgentConfigRefs: []kelos.Ref{{Name: "mcp"}},
				PodOverrides: &kelos.PodOverrides{ServiceAccountName: "agent",
					Labels: map[string]string{dispatch.InboxLabel: failedInbox, "team": "a"},
					Env:    []json.RawMessage{json.RawMessage(`{"name":"A","value":"1"}`)}}}},
	}
}

// TestPrepareCopiesARestartsFailedTask: a restart command's run is the
// failed run's Task under the run's name, as the restart command's
// generation (its inbox annotation and pod label), with the restart's
// marks; nothing is built, and the failed run's Task is left as it was.
func TestPrepareCopiesARestartsFailedTask(t *testing.T) {
	src := failedTask()
	id := run.Identity{Family: run.TaskImplement, Project: "sillage", Variant: "claude-opus", TaskID: 5,
		GordonTaskID: 5, Retry: 1}
	dec := route.Decision{Outcome: route.Dispatch, Families: []route.FamilyDecision{{Family: run.TaskCommand,
		Outcome: route.Dispatch, Runs: []route.Run{{Name: id.Name(), Identity: id, RestartOf: &src}}}}}
	// A builder with no configuration builds nothing: a built run would reject the family.
	dispatch.Preparer{}.Prepare(context.Background(), restartInbox, event.Event{}, route.State{}, &dec)
	fd := dec.Families[0]
	if fd.Outcome != route.Dispatch || fd.Runs[0].Task == nil {
		t.Fatalf("family %s/%q, task %v", fd.Outcome, fd.Reason, fd.Runs[0].Task)
	}
	got := *fd.Runs[0].Task
	wantAnn := map[string]string{dispatch.InboxAnnotation: "90", "task.spe.quebec/correlation": "c",
		dispatch.VersionAnnotation: "v1/v2", dispatch.RestartsAnnotation: "1",
		dispatch.RestartOfAnnotation: "grdn-5-sillage-impl-opus"}
	if got.Metadata.Name != "grdn-5-sillage-impl-opus-retry1" || got.Metadata.UID != "" ||
		!reflect.DeepEqual(got.Metadata.Annotations, wantAnn) || !reflect.DeepEqual(got.Metadata.Labels, src.Metadata.Labels) {
		t.Errorf("metadata %+v", got.Metadata)
	}
	wantPod := map[string]string{dispatch.InboxLabel: "90", "team": "a"}
	w := got.Spec.Worker
	if got.Spec.Prompt != "the same prompt" || got.Spec.Branch != "kelos/task-5" || w.Model != "opus" ||
		w.Effort != "high" || !reflect.DeepEqual(w.PodOverrides.Labels, wantPod) ||
		!reflect.DeepEqual(w.PodOverrides.Env, src.Spec.Worker.PodOverrides.Env) ||
		w.PodOverrides.ServiceAccountName != "agent" || !reflect.DeepEqual(w.AgentConfigRefs, src.Spec.Worker.AgentConfigRefs) {
		t.Errorf("spec %+v, worker %+v, pod %+v", got.Spec, w, w.PodOverrides)
	}
	if !reflect.DeepEqual(src, failedTask()) {
		t.Errorf("the failed run's Task changed: %+v", src)
	}
}

// TestRegeneratedSharesNoPodBytes: the copy's raw pod overrides
// (resources, affinity and each list element) are its own bytes, so a
// write to them leaves the Task it was copied from as it was.
func TestRegeneratedSharesNoPodBytes(t *testing.T) {
	src := failedTask()
	pod := src.Spec.Worker.PodOverrides
	pod.Resources, pod.Affinity = json.RawMessage(`{"cpu":"1"}`), json.RawMessage(`{"a":1}`)
	pod.Volumes = []json.RawMessage{json.RawMessage(`{"name":"v"}`)}
	pod.VolumeMounts = []json.RawMessage{json.RawMessage(`{"name":"m"}`)}
	pod.ExtraInitContainers = []json.RawMessage{json.RawMessage(`{"name":"i"}`)}
	got := dispatch.Regenerated(src, restartInbox).Spec.Worker.PodOverrides
	for _, raw := range [][]byte{got.Resources, got.Affinity, got.Env[0], got.Volumes[0], got.VolumeMounts[0],
		got.ExtraInitContainers[0]} {
		raw[0] = 'X'
	}
	if string(pod.Resources) != `{"cpu":"1"}` || string(pod.Affinity) != `{"a":1}` ||
		string(pod.Env[0]) != `{"name":"A","value":"1"}` || string(pod.Volumes[0]) != `{"name":"v"}` ||
		string(pod.VolumeMounts[0]) != `{"name":"m"}` || string(pod.ExtraInitContainers[0]) != `{"name":"i"}` {
		t.Errorf("the source's pod overrides changed: %+v", *pod)
	}
}

// TestRegeneratedWithoutPodOverrides: a copy whose Task has no pod
// overrides gets the generation label alone; one with no worker only
// its annotation.
func TestRegeneratedWithoutPodOverrides(t *testing.T) {
	src := failedTask()
	src.Spec.Worker.PodOverrides = nil
	got := dispatch.Regenerated(src, restartInbox)
	if l := got.Spec.Worker.PodOverrides.Labels; !reflect.DeepEqual(l, map[string]string{dispatch.InboxLabel: "90"}) {
		t.Errorf("pod labels %v", l)
	}
	if src.Spec.Worker.PodOverrides != nil {
		t.Error("the source's worker changed")
	}
	bare := dispatch.Regenerated(kelos.Task{}, restartInbox)
	if bare.Spec.Worker != nil || bare.Metadata.Annotations[dispatch.InboxAnnotation] != "90" {
		t.Errorf("task %+v", bare)
	}
}
