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

func (c Config) validateMemoryChoices() error {
	for _, name := range slices.Sorted(maps.Keys(c.MemoryChoices)) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return fmt.Errorf("dispatch config: memory_choices contains an empty name")
		}
		if trimmed != name {
			return fmt.Errorf("dispatch config: memory choice %q has leading or trailing whitespace", name)
		}
		value := c.MemoryChoices[name]
		if !wholePositiveBytes(value) {
			return fmt.Errorf("dispatch config: memory choice %q has memory %q, want a positive whole number of bytes as a Kubernetes quantity", name, value)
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

// applyMemory sets the worker's memory limit to the one selectedMemory
// picks, and lowers a composed memory request above it to the limit,
// which Kubernetes requires; the rest of the composed resources stay
// intact.
func (b Builder) applyMemory(in Input, pod *kelos.PodOverrides) (*kelos.PodOverrides, error) {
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
// its default choice (defaultMemory) for a run of a task; its labels select none. A row
// naming a choice memory_choices no longer lists refuses the Task rather
// than falling back on the default.
func (b Builder) selectedMemory(in Input) (string, bool, error) {
	if name := sourceResources(in).Memory; name != "" {
		memory, ok := b.Config.MemoryChoices[name]
		if !ok {
			return "", false, refuse(CodeUnknownMemoryChoice, "the task chooses memory %q, which memory_choices does not list", name)
		}
		return memory, true, nil
	}
	memory, ok := b.defaultMemory(in)
	return memory, ok, nil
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
