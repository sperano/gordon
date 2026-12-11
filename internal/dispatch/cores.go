package dispatch

import (
	"encoding/json"
	"strconv"

	"github.com/sperano/gordon/internal/kelos"
)

// applyCoreLabel overrides only the worker's CPU request. The rest of the
// composed resources stay intact, and an unconfigured label stays inert.
func (b Builder) applyCoreLabel(in Input, pod *kelos.PodOverrides) (*kelos.PodOverrides, error) {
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

func (b Builder) selectedCores(in Input) (int, bool, error) {
	selected := 0
	for _, label := range sourceLabels(in) {
		cores, ok := b.Config.CoreLabels[label]
		if !ok {
			continue
		}
		if selected != 0 && selected != cores {
			return 0, false, refuse(CodeCoreLabelConflict, "labels select both %d and %d cores", selected, cores)
		}
		selected = cores
	}
	return selected, selected != 0, nil
}

// sourceLabels are the labels selecting a run's cores, memory and
// architecture: its fresh task's
// for a Vikunja run, and for a run on a pull request its linked task's
// (route.PRTask), never the pull request's own labels; none for a pull
// request linked to no task.
func sourceLabels(in Input) []string {
	switch {
	case in.Event.Vikunja != nil:
		if in.State.Task != nil {
			return in.State.Task.Labels
		}
		return in.Event.Vikunja.Task.Labels
	case in.Event.GitHub != nil && in.State.PRTask != nil:
		return in.State.PRTask.Labels
	default:
		return nil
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
