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

// receiveAlerts sanitizes a verified Alertmanager notification and
// stores it (describeAlerts, storeAlerts). Its alerts are counted once
// it is stored for the first time, or, when none passed the sanitizing
// and nothing is stored, the dropped ones at once.
func (rc *Receiver) receiveAlerts(ctx context.Context, d event.Delivery) (answer, store.Delivery, int64) {
	sd := store.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body}
	n, err := alert.Parse(sd.Body)
	if err != nil {
		return reject(http.StatusBadRequest, ReasonMalformed), sd, 0
	}
	sd, a, ok := describeAlerts(sd, n)
	if !ok {
		if a.result == ResultIgnored {
			rc.countDropped(n)
		}
		return a, sd, 0
	}
	return rc.storeAlerts(ctx, sd, n)
}

func (rc *Receiver) countDropped(n alert.Notification) {
	rc.Metrics.AlertsReceived.WithLabelValues(metrics.AlertDropped).Add(float64(n.Dropped))
}

// describeAlerts describes the row that stores a sanitized notification
// (internal/alert) in place of the payload, named by that form's digest:
// the annotations and every label outside the allowlist are never
// stored. A notification with no alert left is ignored.
func describeAlerts(sd store.Delivery, n alert.Notification) (store.Delivery, answer, bool) {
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
func (rc *Receiver) storeAlerts(ctx context.Context, sd store.Delivery, n alert.Notification) (answer, store.Delivery, int64) {
	a, sd, id := rc.accept(ctx, sd)
	if a.result != ResultAccepted {
		return a, sd, id
	}
	for _, al := range n.Alerts {
		rc.Metrics.AlertsReceived.WithLabelValues(string(al.Status)).Inc()
	}
	rc.countDropped(n)
	return a, sd, id
}
