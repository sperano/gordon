package config

import (
	"time"

	"github.com/sperano/gordon/internal/profile"
)

// Lifecycle is the worker's Vikunja lifecycle configuration (Gordon 06).
type Lifecycle struct {
	// WriteTokenFile is the file of the Vikunja token the lifecycle's
	// writes use (labels, buckets, assignments, reactions, notices), ""
	// for none: Vikunja actions then stay queued, deferred, as before
	// this stage. Re-read on every write, so a rotated Secret applies
	// without a restart.
	WriteTokenFile string
	// TaskSyncInterval paces the task sync (0: off). It is still read
	// from GORDON_VIKUNJA_RECONCILE_INTERVAL, the name of the deleted
	// Vikunja reconciliation it shared.
	TaskSyncInterval time.Duration
	// The start and failure notices' private links.
	LucarneURL, LucarneCluster, SillageURL string
	// VerboseStart posts the full Vikunja start notice instead of the
	// Task's name alone, linked to its Lucarne run when one is configured.
	VerboseStart bool
}

// GORDON_VIKUNJA_START_NOTICE's values.
const (
	StartNoticeTerse   = "terse"
	StartNoticeVerbose = "verbose"
)

func (r *reader) lifecycle() Lifecycle {
	l := Lifecycle{WriteTokenFile: r.optionalSecretFile("GORDON_VIKUNJA_WRITE_TOKEN_FILE"),
		TaskSyncInterval: r.offDuration("GORDON_VIKUNJA_RECONCILE_INTERVAL"),
		LucarneURL:       r.optionalURL("GORDON_LUCARNE_URL"),
		LucarneCluster:   r.str("GORDON_LUCARNE_CLUSTER", ""),
		SillageURL:       r.optionalURL("GORDON_SILLAGE_URL"),
		VerboseStart:     r.startNotice()}
	return l
}

// startNotice reads GORDON_VIKUNJA_START_NOTICE: true for verbose.
func (r *reader) startNotice() bool {
	switch v := r.str("GORDON_VIKUNJA_START_NOTICE", StartNoticeTerse); v {
	case StartNoticeTerse:
		return false
	case StartNoticeVerbose:
		return true
	default:
		r.fail("GORDON_VIKUNJA_START_NOTICE=%q: want %q or %q", v, StartNoticeTerse, StartNoticeVerbose)
		return false
	}
}

// offDuration is duration for an interval that zero (or unset) turns off.
func (r *reader) offDuration(name string) time.Duration {
	if d, err := time.ParseDuration(r.str(name, "")); err == nil && d == 0 {
		return 0
	}
	return r.duration(name, 0)
}

// optionalURL is baseURL for a URL that may be unset ("").
func (r *reader) optionalURL(name string) string {
	if r.str(name, "") == "" {
		return ""
	}
	return r.baseURL(name, "")
}

// checkWriter refuses a worker without a token to write to Vikunja with
// (its labels, notices and status labels would queue for ever) or without the
// policy its notices key on.
func (r *reader) checkWriter(c Worker) {
	if c.Lifecycle.WriteTokenFile == "" {
		r.fail("GORDON_VIKUNJA_WRITE_TOKEN_FILE is required: Gordon's Vikunja writes need it")
	}
	r.checkLifecyclePolicy(c.Routing.Policy)
}

// checkLifecyclePolicy refuses an empty policy field the Vikunja families
// need: Gordon's own user (without it no notice is trusted, so each is
// posted again) and the web base its links and chain notices match on.
func (r *reader) checkLifecyclePolicy(p profile.Policy) {
	for _, f := range []struct{ name, value string }{
		{"vikunja_service_user", p.VikunjaServiceUser},
		{"vikunja_web_url", p.VikunjaWebURL},
	} {
		if f.value == "" {
			r.fail("GORDON_ROUTING_CONFIG_FILE policy %s is empty: Gordon's Vikunja notices need it", f.name)
		}
	}
}
