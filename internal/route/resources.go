package route

// Resources is a task row's choice of cores, memory limit and
// subscription account, which a run's Task takes before the configured
// defaults: each the name of a choice the trusted configuration lists
// (the dispatch configuration's core_choices and memory_choices keys, the
// run's runner's accounts), "" for none. The configuration keeps what a
// name means; dispatch refuses a name it no longer lists.
//
// DefaultCores and DefaultMemory are the cores and memory defaults of the
// task's project settings, GlobalDefaultCores and GlobalDefaultMemory
// those of the global settings, "" for none. A run whose row chooses none
// takes the project's, else the global one, else the dispatch
// configuration's default_cores and default_memory; dispatch skips a
// name the configuration no longer lists for the next of them.
type Resources struct {
	Cores               string `json:"cores,omitempty"`
	Memory              string `json:"memory,omitempty"`
	Account             string `json:"account,omitempty"`
	DefaultCores        string `json:"default_cores,omitempty"`
	DefaultMemory       string `json:"default_memory,omitempty"`
	GlobalDefaultCores  string `json:"global_default_cores,omitempty"`
	GlobalDefaultMemory string `json:"global_default_memory,omitempty"`
}

// Sizes are r's cores and memory choices alone, which a set-resources
// sets.
func (r Resources) Sizes() Resources {
	return Resources{Cores: r.Cores, Memory: r.Memory}
}
