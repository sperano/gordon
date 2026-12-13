package intake

import (
	"context"
	"net/http"

	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

// ReasonNoAlerts answers a notification none of whose alerts passed the
// sanitizing: nothing is stored.
const ReasonNoAlerts = "no-alerts"

// describeAlerts sanitizes an Alertmanager notification (internal/alert)
// and describes the row that stores its sanitized form in place of the
// payload, named by that form's digest: the annotations and every label
// outside the allowlist are never stored. A body that is not a
// notification is refused 400; one with no alert left is ignored.
func describeAlerts(sd store.Delivery) (store.Delivery, answer, bool) {
	n, err := alert.Parse(sd.Body)
	if err != nil {
		return sd, reject(http.StatusBadRequest, ReasonMalformed), false
	}
	if len(n.Alerts) == 0 {
		return sd, answer{http.StatusAccepted, ResultIgnored, ReasonNoAlerts, "ignored"}, false
	}
	body, err := alert.Encode(n)
	if err != nil {
		return sd, reject(http.StatusBadRequest, ReasonMalformed), false
	}
	sd.Body, sd.Kind = body, event.AlertNotification
	sd.DeliveryKey = event.AlertDeliveryKey(body)
	return sd, answer{}, true
}

// storeAlerts stores a described notification and, once it is stored for
// the first time, counts its alerts by status.
func (rc *Receiver) storeAlerts(ctx context.Context, sd store.Delivery) (answer, store.Delivery, int64) {
	a, sd, id := rc.accept(ctx, sd)
	if a.result != ResultAccepted {
		return a, sd, id
	}
	n, err := alert.Decode(sd.Body)
	if err != nil { // describeAlerts encoded it: never refused
		return a, sd, id
	}
	for _, al := range n.Alerts {
		rc.Metrics.AlertsReceived.WithLabelValues(string(al.Status)).Inc()
	}
	rc.Metrics.AlertsReceived.WithLabelValues(metrics.AlertDropped).Add(float64(n.Dropped))
	return a, sd, id
}
