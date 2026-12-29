package dispatch

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/tasklabel"
)

// A restart's annotations (limit_reaper.RESTARTS, RESTART_OF): its number
// in the chain, and the Task it restarts, which the review supersede reads
// (a restart supersedes nothing).
const (
	RestartsAnnotation  = "kelos.spe.quebec/limit-restarts"
	RestartOfAnnotation = "kelos.spe.quebec/limit-restart-of"
)

// copiedAnnotations are the annotation prefixes a restart keeps: the
// spawners' correlation annotations (limit_reaper.CORRELATION_PREFIX)
// and Gordon's generation and configuration markers; the restart marks
// of the stopped Task are replaced.
var copiedAnnotations = []string{tasklabel.Prefix, "gordon.spe.quebec/"}

// RestartTask is limit_reaper.restart_body: the stopped Task's spec and
// labels under the restart's name, its correlation and Gordon
// annotations, and the restart's own marks. The spec is the stopped
// Task's, unchanged: the same prompt, branch, agent, model and effort;
// its callers then re-pin the model and image to the current routing
// (Repinned).
func RestartTask(t kelos.Task, name string, attempt int) kelos.Task {
	ann := map[string]string{}
	for k, v := range t.Metadata.Annotations {
		for _, p := range copiedAnnotations {
			if strings.HasPrefix(k, p) {
				ann[k] = v
			}
		}
	}
	ann[RestartsAnnotation] = strconv.Itoa(attempt)
	ann[RestartOfAnnotation] = t.Metadata.Name
	return kelos.Task{
		Metadata: kelos.Metadata{Name: name, Labels: maps.Clone(t.Metadata.Labels), Annotations: ann},
		Spec:     t.Spec,
	}
}

// Regenerated is t, a restart's copy, marked as the generation of inbox
// row inboxID (InboxAnnotation, and InboxLabel on its pod): the restart
// a restart command decided is a run of that command's row, not of the
// failed run's. The pod overrides are copied, never shared with the
// Task t was copied from.
func Regenerated(t kelos.Task, inboxID int64) kelos.Task {
	t.Metadata.Annotations = maps.Clone(t.Metadata.Annotations)
	if t.Metadata.Annotations == nil {
		t.Metadata.Annotations = map[string]string{}
	}
	t.Metadata.Annotations[InboxAnnotation] = strconv.FormatInt(inboxID, 10)
	if t.Spec.Worker == nil {
		return t
	}
	w := *t.Spec.Worker
	var pod *kelos.PodOverrides
	if w.PodOverrides != nil {
		p := *w.PodOverrides
		p.Labels = maps.Clone(p.Labels)
		p.Resources, p.Affinity = slices.Clone(p.Resources), slices.Clone(p.Affinity)
		p.Env, p.Volumes = cloneRaws(p.Env), cloneRaws(p.Volumes)
		p.ExtraInitContainers, p.VolumeMounts = cloneRaws(p.ExtraInitContainers), cloneRaws(p.VolumeMounts)
		pod = &p
	}
	w.PodOverrides = withInboxLabel(pod, inboxID)
	w.AgentConfigRefs = slices.Clone(w.AgentConfigRefs)
	t.Spec.Worker = &w
	return t
}

// cloneRaws is a deep copy of raws: each message's bytes copied too.
func cloneRaws(raws []json.RawMessage) []json.RawMessage {
	if raws == nil {
		return nil
	}
	out := make([]json.RawMessage, len(raws))
	for i, r := range raws {
		out[i] = slices.Clone(r)
	}
	return out
}
