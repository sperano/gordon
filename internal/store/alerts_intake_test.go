package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/route"
)

var intakeT0 = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func intakeAlert(status alert.Status, cause, fingerprint, severity string, starts time.Time) route.IntakeAlert {
	a := alert.Alert{Status: status, Name: "Crash", Severity: severity, Fingerprint: fingerprint, StartsAt: starts}
	if status == alert.Resolved {
		a.EndsAt = starts.Add(time.Hour)
	}
	return route.IntakeAlert{Alert: a, Cause: cause}
}

func intakeKeys(alerts []route.IntakeAlert) []string {
	var out []string
	for _, a := range alerts {
		out = append(out, a.Cause+" "+a.Fingerprint+" "+a.StartsAt.Format(time.RFC3339))
	}
	return out
}

// Two notifications holding firings in opposite orders lock them in one
// order: by cause, then fingerprint, then start.
func TestFiringOrderSortsByCauseFingerprintAndStart(t *testing.T) {
	want := []route.IntakeAlert{
		intakeAlert(alert.Firing, "alert/A/ns/a", "0000000000000002", "", intakeT0),
		intakeAlert(alert.Firing, "alert/A/ns/b", "0000000000000001", "", intakeT0),
		intakeAlert(alert.Firing, "alert/A/ns/b", "0000000000000001", "", intakeT0.Add(time.Minute)),
		intakeAlert(alert.Firing, "alert/A/ns/b", "0000000000000002", "", intakeT0),
	}
	for _, in := range [][]route.IntakeAlert{
		{want[3], want[2], want[1], want[0]},
		{want[2], want[0], want[3], want[1]},
	} {
		if got := intakeKeys(firingOrder(in)); !reflect.DeepEqual(got, intakeKeys(want)) {
			t.Fatalf("order %v, want %v", got, intakeKeys(want))
		}
	}
}

// firingOrder leaves its input as it is: the decision keeps its alerts.
func TestFiringOrderKeepsTheInput(t *testing.T) {
	in := []route.IntakeAlert{
		intakeAlert(alert.Firing, "alert/A/ns/b", "0000000000000001", "", intakeT0),
		intakeAlert(alert.Firing, "alert/A/ns/a", "0000000000000001", "", intakeT0),
	}
	firingOrder(in)
	if in[0].Cause != "alert/A/ns/b" {
		t.Fatalf("input reordered: %v", intakeKeys(in))
	}
}

// Each cause gets one update, in key order, after all its firings: the
// new firings counted with the newest start and the last one's severity,
// a resolution with the latest end, and a resolution-only cause keeping
// its resolution's severity for an insert.
func TestCauseUpdatesFoldsEachCauseOnceInKeyOrder(t *testing.T) {
	a, b, c := "alert/A/ns/a", "alert/A/ns/b", "alert/A/ns/c"
	changed := firingOrder([]route.IntakeAlert{
		intakeAlert(alert.Resolved, c, "0000000000000003", "info", intakeT0),
		intakeAlert(alert.Firing, b, "0000000000000002", "critical", intakeT0.Add(2*time.Minute)),
		intakeAlert(alert.Firing, a, "0000000000000009", "warning", intakeT0),
		intakeAlert(alert.Resolved, b, "0000000000000003", "warning", intakeT0),
		intakeAlert(alert.Firing, b, "0000000000000001", "warning", intakeT0.Add(5*time.Minute)),
		// Last in firing order but ending first: the latest end is fp3's.
		intakeAlert(alert.Resolved, b, "0000000000000004", "warning", intakeT0.Add(-time.Hour)),
	})
	want := []causeUpdate{
		{Key: a, Name: "Crash", Severity: "warning", Fired: 1, LastFired: intakeT0},
		{Key: b, Name: "Crash", Severity: "critical", Fired: 2, LastFired: intakeT0.Add(5 * time.Minute),
			Resolved: true, LastResolved: intakeT0.Add(time.Hour)},
		{Key: c, Name: "Crash", Severity: "info", Resolved: true, LastResolved: intakeT0.Add(time.Hour)},
	}
	if got := causeUpdates(changed); !reflect.DeepEqual(got, want) {
		t.Fatalf("updates\n%+v\nwant\n%+v", got, want)
	}
}

func TestCauseUpdatesOfNothingIsNone(t *testing.T) {
	if got := causeUpdates(nil); got != nil {
		t.Fatalf("updates %+v, want none", got)
	}
}
