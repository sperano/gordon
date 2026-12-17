package config

import (
	"time"

	"github.com/sperano/gordon/internal/profile"
)

// Lifecycle is the worker's task lifecycle configuration (Gordon 06).
type Lifecycle struct {
	// WebURL is Gordon's web app, whose task pages the start, restart
	// and failure notices link (<web>/tasks/<Gordon id>), and the chain
	// and blocker notices too, by Vikunja id (<web>/vikunja/tasks/<id>);
	// "" for no link, the chain and blocker notices then linking
	// Vikunja's task pages.
	WebURL string
	// VerboseStart posts the full start notice instead of the
	// Task's name alone, linked to the task's page when WebURL is set.
	VerboseStart bool
}

// StartNoticeVar picks the start notice: StartNoticeTerse (the default)
// or StartNoticeVerbose.
const StartNoticeVar = "GORDON_START_NOTICE"

// StartNoticeVar's values.
const (
	StartNoticeTerse   = "terse"
	StartNoticeVerbose = "verbose"
)

func (r *reader) lifecycle() Lifecycle {
	l := Lifecycle{WebURL: r.optionalURL("GORDON_WEB_URL"), VerboseStart: r.startNotice()}
	return l
}

// startNotice reads StartNoticeVar: true for verbose.
func (r *reader) startNotice() bool {
	switch v := r.str(StartNoticeVar, StartNoticeTerse); v {
	case StartNoticeTerse:
		return false
	case StartNoticeVerbose:
		return true
	default:
		r.fail("%s=%q: want %q or %q", StartNoticeVar, v, StartNoticeTerse, StartNoticeVerbose)
		return false
	}
}

// offDuration is duration for an interval that zero (or unset) turns off.
func (r *reader) offDuration(name string) time.Duration {
	return r.offDurationOr(name, 0)
}

// offDurationOr is name's positive duration, def when unset, 0 for "0"
// (off).
func (r *reader) offDurationOr(name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(r.str(name, "")); err == nil && d == 0 {
		return 0
	}
	return r.duration(name, def)
}

// optionalURL is baseURL for a URL that may be unset ("").
func (r *reader) optionalURL(name string) string {
	if r.str(name, "") == "" {
		return ""
	}
	return r.baseURL(name, "")
}

// checkLifecyclePolicy refuses an empty policy field the task lifecycle
// needs: Gordon's own user (without it no notice is trusted, so each is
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
