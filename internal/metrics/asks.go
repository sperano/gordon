package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/sperano/gordon/internal/action"
)

// AskKinds are the kind label values of the ask gauge.
var AskKinds = []string{string(action.AskSession), string(action.ChatSession)}

// asks creates the ask lane's metrics.
func (m *Metrics) asks() {
	m.AskOldest = gauge("ask_oldest_open_age_seconds",
		"Age of the oldest ask still being tried (queued, not answered nor dead-lettered), by kind.", "kind")
	m.AsksStalled = prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace, Name: "ask_stall_notices_total",
		Help: "Notices recorded on a task whose ask had no reply past the stall threshold."})
}

// SetOldestAsks sets the ask gauge from ages, by kind; a kind missing
// from ages is zero, and a kind outside AskKinds is left out.
func (m *Metrics) SetOldestAsks(ages map[string]time.Duration) {
	for _, k := range AskKinds {
		m.AskOldest.WithLabelValues(k).Set(ages[k].Seconds())
	}
}
