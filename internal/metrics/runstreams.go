package metrics

import "github.com/sperano/gordon/internal/store"

// runStreams creates the gauges of the run streams waiting for a
// follower.
func (m *Metrics) runStreams() {
	m.RunStreamsWaiting = gauge("run_streams_waiting",
		"Run streams waiting for a follower, by class (task, other, backfill).", "class")
	m.RunStreamsWaitingAge = gauge("run_streams_waiting_oldest_age_seconds",
		"How long the run stream waiting longest for a follower has waited, by class.", "class")
}

// SetWaitingRunStreams sets the waiting gauges from waiting, by class
// (store.StreamClasses); a class missing from waiting is zero, and one
// outside StreamClasses is left out.
func (m *Metrics) SetWaitingRunStreams(waiting map[string]store.StreamWait) {
	for _, c := range store.StreamClasses {
		w := waiting[c]
		m.RunStreamsWaiting.WithLabelValues(c).Set(float64(w.Count))
		m.RunStreamsWaitingAge.WithLabelValues(c).Set(w.Oldest.Seconds())
	}
}
