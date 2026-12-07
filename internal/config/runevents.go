package config

import "time"

// RunEvents is the run event follower's configuration (nextgen Gordon
// M2.2): where Lucarne's API is, how many runs one worker follows at
// once, and how long a stream is kept after its last write.
type RunEvents struct {
	// LucarneAPIURL is Lucarne's in-cluster base URL, "" to follow
	// nothing. The run keys' cluster is Lifecycle.LucarneCluster.
	LucarneAPIURL string
	Followers     int
	Retention     time.Duration
}

// Run event defaults: Lucarne follows at most 16 runs, so one worker
// takes half; a stream is kept a month after its last write.
const (
	DefaultRunEventFollowers = 8
	DefaultRunEventRetention = 30 * 24 * time.Hour
)

func (r *reader) runEvents() RunEvents {
	return RunEvents{LucarneAPIURL: r.optionalURL("GORDON_LUCARNE_API_URL"),
		Followers: r.integer("GORDON_RUN_EVENTS_FOLLOWERS", DefaultRunEventFollowers, 1),
		Retention: r.duration("GORDON_RUN_EVENTS_RETENTION", DefaultRunEventRetention)}
}

// checkRunEvents refuses a follower without the cluster its run keys
// name.
func (r *reader) checkRunEvents(c Worker) {
	if c.RunEvents.LucarneAPIURL != "" && c.Lifecycle.LucarneCluster == "" {
		r.fail("GORDON_LUCARNE_API_URL needs GORDON_LUCARNE_CLUSTER (the run keys' cluster)")
	}
}
