package config

import "time"

// RunEvents is the run event follower's configuration (nextgen Gordon
// M2.2, reading the pods since M3.4b): whether the worker reads each
// run's output from its pods, how many runs one worker follows at once,
// and how long a stream is kept after its last write.
type RunEvents struct {
	// On follows runs; the API server is Kelos's (GORDON_KELOS_API_URL).
	On bool
	// Cluster is the run keys' cluster.
	Cluster   string
	Followers int
	Retention time.Duration
}

// GORDON_RUN_EVENTS values.
const (
	RunEventsOff = "off"
	RunEventsOn  = "on"
)

// Run event defaults: a worker follows 8 runs at once, each holding up
// to 64 MiB (its retained events and as much of replay); a stream is
// kept a month after its last write.
const (
	DefaultRunEventFollowers = 8
	DefaultRunEventRetention = 30 * 24 * time.Hour
)

// The run keys' cluster setting, and the name it had while Lucarne
// served the runs, still read when the new one is unset.
const (
	RunEventsClusterVar       = "GORDON_RUN_EVENTS_CLUSTER"
	LegacyRunEventsClusterVar = "GORDON_LUCARNE_CLUSTER"
)

func (r *reader) runEvents() RunEvents {
	return RunEvents{On: r.runEventsOn(),
		Cluster:   r.str(RunEventsClusterVar, r.str(LegacyRunEventsClusterVar, "")),
		Followers: r.integer("GORDON_RUN_EVENTS_FOLLOWERS", DefaultRunEventFollowers, 1),
		Retention: r.duration("GORDON_RUN_EVENTS_RETENTION", DefaultRunEventRetention)}
}

// runEventsOn reads GORDON_RUN_EVENTS: true for on.
func (r *reader) runEventsOn() bool {
	switch v := r.str("GORDON_RUN_EVENTS", RunEventsOff); v {
	case RunEventsOff:
		return false
	case RunEventsOn:
		return true
	default:
		r.fail("GORDON_RUN_EVENTS=%q: want %q or %q", v, RunEventsOff, RunEventsOn)
		return false
	}
}

// checkRunEvents refuses a follower without the cluster its run keys
// name.
func (r *reader) checkRunEvents(c Worker) {
	if c.RunEvents.On && c.RunEvents.Cluster == "" {
		r.fail("GORDON_RUN_EVENTS=on needs %s (the run keys' cluster)", RunEventsClusterVar)
	}
}
