package dispatch

import "fmt"

// validateDefaultChoices checks that default_cores and default_memory,
// when set, name a configured choice.
func (c Config) validateDefaultChoices() error {
	if _, ok := c.CoreChoices[c.DefaultCores]; c.DefaultCores != "" && !ok {
		return fmt.Errorf("dispatch config: default_cores %q is not a core_choices choice", c.DefaultCores)
	}
	if _, ok := c.MemoryChoices[c.DefaultMemory]; c.DefaultMemory != "" && !ok {
		return fmt.Errorf("dispatch config: default_memory %q is not a memory_choices choice", c.DefaultMemory)
	}
	return nil
}

// hasTask reports whether a run has a task whose choices it takes: every
// task run, and a run on a pull request linked to a task.
func hasTask(in Input) bool {
	switch {
	case in.Event.OnTask != nil:
		return true
	case in.Event.GitHub != nil && in.State.PRTask != nil:
		return in.State.PRTask.Row
	default:
		return false
	}
}

// defaultCores are the cores of a run of a task's default choice: its
// settings' (route.Resources.DefaultCores) when core_choices lists it,
// else default_cores'; ok false without one (no default, or no task).
func (b Builder) defaultCores(in Input) (int, bool) {
	if !hasTask(in) {
		return 0, false
	}
	if cores, ok := b.Config.CoreChoices[sourceResources(in).DefaultCores]; ok {
		return cores, true
	}
	if b.Config.DefaultCores == "" {
		return 0, false
	}
	return b.Config.CoreChoices[b.Config.DefaultCores], true
}

// defaultMemory is the memory limit of a run of a task's default choice:
// its settings' (route.Resources.DefaultMemory) when memory_choices lists
// it, else default_memory's; ok false without one (no default, or no
// task).
func (b Builder) defaultMemory(in Input) (string, bool) {
	if !hasTask(in) {
		return "", false
	}
	if memory, ok := b.Config.MemoryChoices[sourceResources(in).DefaultMemory]; ok {
		return memory, true
	}
	if b.Config.DefaultMemory == "" {
		return "", false
	}
	return b.Config.MemoryChoices[b.Config.DefaultMemory], true
}
