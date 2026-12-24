package graph

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// ErrUnknownChoice refuses a settings edit whose cores or memory default
// names none of the configured choices.
var ErrUnknownChoice = errors.New("not a configured choice")

// resourceDefaultsEdit is a settings edit's cores and memory defaults as
// the store writes them: nil (keep the stored ones) for nil, an
// ErrUnknownChoice for a name c does not list.
func (c Choices) resourceDefaultsEdit(in *ResourceDefaultsInput) (*store.ResourceDefaults, error) {
	if in == nil {
		return nil, nil
	}
	d := store.ResourceDefaults{Cores: deref(in.Cores), Memory: deref(in.Memory)}
	if _, ok := c.Cores[d.Cores]; d.Cores != "" && !ok {
		return nil, fmt.Errorf("default cores %q: %w", d.Cores, ErrUnknownChoice)
	}
	if _, ok := c.Memory[d.Memory]; d.Memory != "" && !ok {
		return nil, fmt.Errorf("default memory %q: %w", d.Memory, ErrUnknownChoice)
	}
	return &d, nil
}

// resourceDefaultsOf are stored defaults as the schema's, each "" null;
// none for nil.
func resourceDefaultsOf(d *store.ResourceDefaults) *ResourceDefaults {
	if d == nil {
		return &ResourceDefaults{}
	}
	return &ResourceDefaults{Cores: optional(d.Cores), Memory: optional(d.Memory)}
}

// withDefaults are c with the settings' defaults d in place of the
// deployment's: each the project's where c lists it, else the global
// one where c lists it, else the deployment's, as dispatch resolves a
// run's default choice.
func (c Choices) withDefaults(d store.ResourceDefaultLevels) Choices {
	for _, level := range []store.ResourceDefaults{d.Global, d.Project} {
		if _, ok := c.Cores[level.Cores]; ok && level.Cores != "" {
			c.DefaultCores = level.Cores
		}
		if _, ok := c.Memory[level.Memory]; ok && level.Memory != "" {
			c.DefaultMemory = level.Memory
		}
	}
	return c
}

// projectChoices are the configured choices with project's defaults
// marked (store.Store.ResourceDefaults: its settings', else the global
// ones, else the deployment's, an unlisted one skipped).
func (r *Resolver) projectChoices(ctx context.Context, project string) (Choices, error) {
	d, err := r.Store.ResourceDefaults(ctx, project)
	if err != nil {
		return Choices{}, err
	}
	return r.Choices.withDefaults(d), nil
}
