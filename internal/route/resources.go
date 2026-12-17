package route

// Resources is a task row's choice of cores and memory limit, which a
// run's Task takes before the configured defaults: each the name of a
// choice the trusted dispatch configuration lists (its core_choices and
// memory_choices keys), "" for none. The configuration keeps what a name
// means; dispatch refuses a name it no longer lists.
type Resources struct {
	Cores  string `json:"cores,omitempty"`
	Memory string `json:"memory,omitempty"`
}
