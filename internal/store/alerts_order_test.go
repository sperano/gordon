package store

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/route"
)

func orderAlert(cause, fingerprint string, starts time.Time) route.IntakeAlert {
	return route.IntakeAlert{Alert: alert.Alert{Fingerprint: fingerprint, StartsAt: starts}, Cause: cause}
}

// Two notifications holding one cause's firings in opposite orders lock
// them in one order: by cause, then fingerprint, then start.
func TestCompareIntakeAlertsOrdersByCauseFingerprintAndStart(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	want := []route.IntakeAlert{
		orderAlert("alert/A/ns/a", "0000000000000002", t0),
		orderAlert("alert/A/ns/b", "0000000000000001", t0),
		orderAlert("alert/A/ns/b", "0000000000000001", t0.Add(time.Minute)),
		orderAlert("alert/A/ns/b", "0000000000000002", t0),
	}
	for _, in := range [][]route.IntakeAlert{
		{want[3], want[2], want[1], want[0]},
		{want[2], want[0], want[3], want[1]},
	} {
		got := slices.Clone(in)
		slices.SortFunc(got, compareIntakeAlerts)
		for i := range want {
			if got[i].Cause != want[i].Cause || got[i].Fingerprint != want[i].Fingerprint ||
				!got[i].StartsAt.Equal(want[i].StartsAt) {
				t.Fatalf("order %+v, want %+v", got, want)
			}
		}
	}
}
