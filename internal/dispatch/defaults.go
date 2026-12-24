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
// project settings' (route.Resources.DefaultCores), else the global
// settings' (GlobalDefaultCores), else default_cores', each skipped when
// core_choices does not list it; ok false without one (no default, or no
// task).
func (b Builder) defaultCores(in Input) (int, bool) {
	if !hasTask(in) {
		return 0, false
	}
	r := sourceResources(in)
	return firstListed(b.Config.CoreChoices, r.DefaultCores, r.GlobalDefaultCores, b.Config.DefaultCores)
}

// defaultMemory is the memory limit of a run of a task's default choice:
// its project settings' (route.Resources.DefaultMemory), else the global
// settings' (GlobalDefaultMemory), else default_memory's, each skipped
// when memory_choices does not list it; ok false without one (no
// default, or no task).
func (b Builder) defaultMemory(in Input) (string, bool) {
	if !hasTask(in) {
		return "", false
	}
	r := sourceResources(in)
	return firstListed(b.Config.MemoryChoices, r.DefaultMemory, r.GlobalDefaultMemory, b.Config.DefaultMemory)
}

// firstListed is what choices maps the first of names it lists to; ok
// false when it lists none ("" is never a choice).
func firstListed[V any](choices map[string]V, names ...string) (V, bool) {
	for _, name := range names {
		if v, ok := choices[name]; ok && name != "" {
			return v, true
		}
	}
	var zero V
	return zero, false
}
