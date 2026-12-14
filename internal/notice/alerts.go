package notice

import (
	"fmt"
	"time"
	// The image is FROM scratch: the owner's zone comes with the binary.
	_ "time/tzdata"
)

// Kinds of the alert pass's notices (internal/alerttriage).
const (
	AlertFired    = "alert-fired"
	AlertResolved = "alert-resolved"
	AlertLimit    = "alert-limit"
)

// ownerZone is the zone the owner reads times in; a notice gives it
// first, then UTC.
const ownerZone = "America/Los_Angeles"

// owner is ownerZone, loaded once (embedded: never fails).
var owner = mustZone(ownerZone)

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// ownerTime is t in the owner's zone, then in UTC: "2026-12-13 02:00 PST
// (10:00 UTC)".
func ownerTime(t time.Time) string {
	return t.In(owner).Format("2006-01-02 15:04 MST") + " (" + t.UTC().Format("15:04 MST") + ")"
}

// AlertFiredText is the comment on an open triage task whose cause fired
// again: when, and how many firings it has seen.
func AlertFiredText(cause string, at time.Time, count int) string {
	return fmt.Sprintf("%s FIRED AGAIN AT %s, ×%d. THIS TASK IS STILL OPEN, SO NO NEW TRIAGE RUN. "+
		"THE OWLS ARE NOT WHAT THEY SEEM!", code(cause), ownerTime(at), count)
}

// AlertResolvedText is the comment on an open triage task whose cause
// resolved: the task stays open for the owner to close.
func AlertResolvedText(cause string, at time.Time) string {
	return fmt.Sprintf("%s RESOLVED AT %s. THIS TASK STAYS OPEN: CLOSE IT ONCE THE CAUSE IS FIXED.",
		code(cause), ownerTime(at))
}

// AlertLimitText is the notice of the alert triage's daily limit: no run
// until a batch of the rolling day ages out; the waiting causes go first
// then.
func AlertLimitText(runs, waiting int) string {
	return fmt.Sprintf("ALERT TRIAGE LIMIT REACHED: %d RUNS IN THE LAST 24 HOURS. %d CAUSES WAITING, "+
		"NONE DROPPED: THEY GO FIRST ONCE THERE IS ROOM.", runs, waiting)
}
