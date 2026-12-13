package graph

import (
	"context"

	"github.com/sperano/gordon/internal/pods"
)

// PodReader reads the agents' namespace's live pods (pods.Reader): all
// of them, or those of some runs.
type PodReader interface {
	Read(ctx context.Context) (pods.Snapshot, error)
	RunPods(ctx context.Context, names []string) (map[string]string, error)
}

// PodRows weighs pods: a pod and its run's row each, at most pods.MaxPods.
const PodRows = 2 * pods.MaxPods

// podKinds are the schema's kinds of pods.Description's.
var podKinds = map[string]PodKind{pods.KindRun: PodKindRun, pods.KindSession: PodKindSession, pods.KindOther: PodKindOther}

// readPods answers the pods query: OFF without a reader, DOWN when it
// fails (the reader logs why).
func (r *Resolver) readPods(ctx context.Context) *Pods {
	if r.Pods == nil {
		return &Pods{Status: PodsStatusOff, Pods: []Pod{}}
	}
	snap, err := r.Pods.Read(ctx)
	if err != nil {
		return &Pods{Status: PodsStatusDown, Pods: []Pod{}}
	}
	out := &Pods{Status: PodsStatusUp, Namespace: snap.Namespace, Metrics: snap.Metrics, Truncated: snap.Truncated,
		Pods: make([]Pod, len(snap.Pods))}
	for i, p := range snap.Pods {
		out.Pods[i] = podOf(p)
	}
	return out
}

// podOf is a read pod as the schema has it.
func podOf(p pods.Pod) Pod {
	d := p.Description
	out := Pod{Name: p.Name, Kind: podKinds[d.Kind], Description: d.Text, Detail: optional(d.Detail),
		Project: optional(d.Project),
		Agent:   optional(d.Agent), Phase: p.Phase, Node: p.Node, CreatedAt: p.Created, StartedAt: p.Started,
		Ready: p.Ready, Containers: p.Containers, Restarts: p.Restarts,
		Requests: podResources(p.Requests), Limits: podResources(p.Limits)}
	if d.TaskID != 0 {
		id := ID(d.TaskID)
		out.TaskID = &id
	}
	if p.Usage != nil {
		out.Usage = podResources(*p.Usage)
	}
	return out
}

func podResources(r pods.Resources) *PodResources {
	return &PodResources{CPUMillis: r.CPUMillis, MemoryBytes: r.MemoryBytes}
}
