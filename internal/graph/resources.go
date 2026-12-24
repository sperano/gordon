package graph

import (
	"cmp"
	"context"
	"slices"

	"k8s.io/apimachinery/pkg/api/resource"
)

// Choices are the trusted dispatch configuration's cores and memory
// choices (core_choices, memory_choices): what a task's cores and memory
// may name, and what each means; and the names of the deployment's
// defaults among them (default_cores, default_memory), "" for none, which
// a project's or the global settings' defaults replace (withDefaults).
type Choices struct {
	Cores         map[string]int
	Memory        map[string]string
	DefaultCores  string
	DefaultMemory string
}

// coreChoices are the configured cores choices, fewest cores first, then
// by name; never nil.
func (c Choices) coreChoices() []CoreChoice {
	out := make([]CoreChoice, 0, len(c.Cores))
	for name, cores := range c.Cores {
		out = append(out, CoreChoice{Name: name, Cores: cores, Default: name == c.DefaultCores})
	}
	slices.SortFunc(out, func(a, b CoreChoice) int {
		return cmp.Or(cmp.Compare(a.Cores, b.Cores), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// memoryChoices are the configured memory choices, smallest limit first
// (aliases of one quantity, "1Gi" and "1024Mi", by name), never nil. The
// configuration's validation guarantees every limit is a quantity; one
// that is not would sort last.
func (c Choices) memoryChoices() []MemoryChoice {
	out := make([]MemoryChoice, 0, len(c.Memory))
	for name, memory := range c.Memory {
		out = append(out, MemoryChoice{Name: name, Memory: memory, Default: name == c.DefaultMemory})
	}
	slices.SortFunc(out, func(a, b MemoryChoice) int {
		return cmp.Or(compareMemory(a.Memory, b.Memory), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// compareMemory compares two memory limits as quantities, one that is no
// quantity after every one that is (two such as strings).
func compareMemory(a, b string) int {
	qa, errA := resource.ParseQuantity(a)
	qb, errB := resource.ParseQuantity(b)
	switch {
	case errA != nil && errB != nil:
		return cmp.Compare(a, b)
	case errA != nil:
		return 1
	case errB != nil:
		return -1
	}
	return qa.Cmp(qb)
}

// taskChoices are the cores and memory choices a task of project may be
// set to: the configured ones, the project's defaults marked
// (projectChoices), none in a project the routing
// configuration does not name (the worker decides no command on its
// tasks).
func (r *Resolver) taskChoices(ctx context.Context, project string) ([]CoreChoice, []MemoryChoice, error) {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return []CoreChoice{}, []MemoryChoice{}, nil
	}
	c, err := r.projectChoices(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	return c.coreChoices(), c.memoryChoices(), nil
}
