package dispatch

import (
	"encoding/json"
	"strconv"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
)

// applyCores overrides only the worker's CPU request with the cores
// selectedCores picks. The rest of the composed resources stay intact.
func (b Builder) applyCores(in Input, pod *kelos.PodOverrides) (*kelos.PodOverrides, error) {
	cores, ok, err := b.selectedCores(in)
	if err != nil || !ok {
		return pod, err
	}
	if pod == nil {
		pod = &kelos.PodOverrides{}
	}
	pod.Resources, err = resourcesWithCores(pod.Resources, cores)
	return pod, err
}

// selectedCores are the cores the run's task row chooses, else
// its default choice (defaultCores) for a run of a task; its labels select none. A row
// naming a choice core_choices no longer lists refuses the Task rather
// than falling back on the default.
func (b Builder) selectedCores(in Input) (int, bool, error) {
	if name := sourceResources(in).Cores; name != "" {
		cores, ok := b.Config.CoreChoices[name]
		if !ok {
			return 0, false, refuse(CodeUnknownCoreChoice, "the task chooses cores %q, which core_choices does not list", name)
		}
		return cores, true, nil
	}
	cores, ok := b.defaultCores(in)
	return cores, ok, nil
}

// sourceLabels are the labels selecting a run's architecture: its fresh
// task's
// for a task run, and for a run on a pull request its linked task's
// (route.PRTask), never the pull request's own labels; none for a pull
// request linked to no task.
func sourceLabels(in Input) []string {
	switch {
	case in.Event.OnTask != nil:
		if in.State.Task != nil {
			return in.State.Task.Labels
		}
		return in.Event.OnTask.Task.Labels
	case in.Event.GitHub != nil && in.State.PRTask != nil:
		return in.State.PRTask.Labels
	default:
		return nil
	}
}

// sourceResources are the cores and memory choices of a run's task
// row: its fresh task's for a task run, its linked task's for a run on a pull request; none when unread
// or without a task.
func sourceResources(in Input) route.Resources {
	switch {
	case in.Event.OnTask != nil && in.State.TaskResources != nil:
		return *in.State.TaskResources
	case in.Event.GitHub != nil && in.State.PRTask != nil:
		return in.State.PRTask.Resources
	default:
		return route.Resources{}
	}
}

func resourcesWithCores(raw json.RawMessage, cores int) (json.RawMessage, error) {
	resources, err := decodeResources(raw)
	if err != nil {
		return nil, err
	}
	requests, err := section(resources, requestsKey)
	if err != nil {
		return nil, err
	}
	requests.set(cpuKey, strconv.Itoa(cores))
	return encodeResources(resources, map[string]resourceList{requestsKey: requests})
}
