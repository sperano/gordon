package tasksync

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// Choices are the dispatch configuration's cores and memory choices (its
// core_labels and memory_labels), by name: the labels a task row's
// choices are filled from.
type Choices struct {
	Cores  map[string]int
	Memory map[string]string
}

// fill sets row's cores and memory choices from t's labels: the one
// label of each map t carries. None, or two (even aliases of one value),
// leave the choice empty, which store.SyncTasks reads as none given: the
// row keeps what it has, and dispatch then reads the labels themselves
// as before (refusing two that disagree).
func (c Choices) fill(row *store.TaskRow, t event.Task) {
	row.Cores = onlyLabel(t.Labels, c.Cores)
	row.Memory = onlyLabel(t.Labels, c.Memory)
}

// onlyLabel is the one label of labels that choices has, "" for none or
// more than one.
func onlyLabel[V any](labels []string, choices map[string]V) string {
	found := ""
	for _, l := range labels {
		if _, ok := choices[l]; !ok || l == found {
			continue
		}
		if found != "" {
			return ""
		}
		found = l
	}
	return found
}
