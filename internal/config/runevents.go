package config

import "time"

// RunEvents is the run event follower's configuration (nextgen Gordon
// M2.2, reading the pods since M3.4b): whether the worker reads each
// run's output from its pods, how many runs one worker follows at once,
// and how long a stream is kept after its last write.
type RunEvents struct {
	// On follows runs; the run keys' cluster is Lifecycle.LucarneCluster
	// and the API server Kelos's (GORDON_KELOS_API_URL).
	On        bool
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

func (r *reader) runEvents() RunEvents {
	return RunEvents{On: r.runEventsOn(),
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
	if c.RunEvents.On && c.Lifecycle.LucarneCluster == "" {
		r.fail("GORDON_RUN_EVENTS=on needs GORDON_LUCARNE_CLUSTER (the run keys' cluster)")
	}
}
