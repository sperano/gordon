package dispatch

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/sperano/gordon/internal/kelos"
)

func (c Config) validateMemoryLabels() error {
	for _, label := range slices.Sorted(maps.Keys(c.MemoryLabels)) {
		trimmed := strings.TrimSpace(label)
		if trimmed == "" {
			return fmt.Errorf("dispatch config: memory_labels contains an empty label")
		}
		if trimmed != label {
			return fmt.Errorf("dispatch config: memory label %q has leading or trailing whitespace", label)
		}
		value := c.MemoryLabels[label]
		if !wholePositiveBytes(value) {
			return fmt.Errorf("dispatch config: memory label %q has memory %q, want a positive whole number of bytes as a Kubernetes quantity", label, value)
		}
	}
	return nil
}

// wholePositiveBytes reports whether value is a Kubernetes quantity of at
// least one whole byte: Kubernetes rounds a fractional memory limit ("500m",
// "0.5") up to one byte, which would OOM-kill the agent at once.
func wholePositiveBytes(value string) bool {
	q, err := resource.ParseQuantity(value)
	if err != nil {
		return false
	}
	bytes := q.Value() // rounded up to a whole byte
	return bytes > 0 && q.Cmp(*resource.NewQuantity(bytes, resource.BinarySI)) == 0
}

// applyMemoryLabel sets the worker's memory limit to the one
// selectedMemory picks (the task row's choice, else its labels, else the
// default), and lowers a composed memory request above it to the limit, which
// Kubernetes requires; the rest of the composed resources stay intact, and
// an unconfigured label stays inert.
func (b Builder) applyMemoryLabel(in Input, pod *kelos.PodOverrides) (*kelos.PodOverrides, error) {
	memory, ok, err := b.selectedMemory(in)
	if err != nil || !ok {
		return pod, err
	}
	if pod == nil {
		pod = &kelos.PodOverrides{}
	}
	pod.Resources, err = resourcesWithMemoryLimit(pod.Resources, memory)
	return pod, err
}

// selectedMemory is the memory limit the run's task row chooses, else
// the one its labels select, else default_memory's for a run of a task.
func (b Builder) selectedMemory(in Input) (string, bool, error) {
	memory, ok, err := b.chosenMemory(in)
	if err != nil || ok {
		return memory, ok, err
	}
	memory, ok = b.defaultMemory(in)
	return memory, ok, nil
}

// chosenMemory is the memory limit the run's task row chooses, else
// the one its labels select: aliases of one quantity ("1Gi" and
// "1024Mi") agree, different ones refuse the Task, and so does a row
// naming a choice memory_labels no longer lists.
func (b Builder) chosenMemory(in Input) (string, bool, error) {
	if name := sourceResources(in).Memory; name != "" {
		memory, ok := b.Config.MemoryLabels[name]
		if !ok {
			return "", false, refuse(CodeUnknownMemoryChoice, "the task chooses memory %q, which memory_labels does not list", name)
		}
		return memory, true, nil
	}
	selected := ""
	for _, label := range sourceLabels(in) {
		memory, ok := b.Config.MemoryLabels[label]
		if !ok {
			continue
		}
		if selected != "" {
			cmp, err := compareQuantities(selected, memory)
			if err != nil {
				return "", false, err
			}
			if cmp != 0 {
				return "", false, refuse(CodeMemoryLabelConflict, "labels select both %s and %s of memory", selected, memory)
			}
		}
		selected = memory
	}
	return selected, selected != "", nil
}

func resourcesWithMemoryLimit(raw json.RawMessage, memory string) (json.RawMessage, error) {
	resources, err := decodeResources(raw)
	if err != nil {
		return nil, err
	}
	sections := map[string]resourceList{}
	for _, key := range []string{requestsKey, limitsKey} {
		if sections[key], err = section(resources, key); err != nil {
			return nil, err
		}
	}
	sections[limitsKey].set(memoryKey, memory)
	request, ok, err := sections[requestsKey].quantity(requestsKey, memoryKey)
	if err != nil {
		return nil, err
	}
	if !ok {
		// Nothing to lower: the composed requests stay as they are, absent
		// ones included.
		delete(sections, requestsKey)
		return encodeResources(resources, sections)
	}
	cmp, err := compareQuantities(request, memory)
	if err != nil {
		return nil, err
	}
	if cmp > 0 {
		sections[requestsKey].set(memoryKey, memory)
	}
	return encodeResources(resources, sections)
}

// compareQuantities compares two Kubernetes quantities as Quantity.Cmp
// does; one that is no quantity refuses the Task's pod.
func compareQuantities(a, b string) (int, error) {
	qa, err := resource.ParseQuantity(a)
	if err != nil {
		return 0, refuse(CodePod, "memory %q is not a quantity", a)
	}
	qb, err := resource.ParseQuantity(b)
	if err != nil {
		return 0, refuse(CodePod, "memory %q is not a quantity", b)
	}
	return qa.Cmp(qb), nil
}
