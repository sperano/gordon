package event

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/sperano/gordon/internal/alert"
)

// SourceAlertmanager is Alertmanager's webhook: the receiver checks its
// bearer token, sanitizes the notification (internal/alert) and stores
// the sanitized form in place of the payload.
const SourceAlertmanager Source = "alertmanager"

// Alertmanager kinds: a notification the receiver stored, and a batch of
// causes the worker's alert pass queued itself (SyntheticHeader), whose
// decision dispatches the batch's triage run.
const (
	AlertNotification Kind = "alertmanager/notification"
	AlertBatchKind    Kind = "alertmanager/batch"
)

// SyntheticAlertBatch is the SyntheticHeader value of an alert batch.
const SyntheticAlertBatch = "alert-batch"

// Delivery key prefixes of the two kinds.
const (
	AlertBodyKeyPrefix  = "alertmanager/body/"
	AlertBatchKeyPrefix = "alertmanager/batch/"
)

// alertBodyDigestBytes is how much of a stored notification's digest its
// delivery key carries.
const alertBodyDigestBytes = 16

// AlertDeliveryKey names a stored notification by its sanitized body:
// Alertmanager resending a group unchanged is the same delivery.
func AlertDeliveryKey(body []byte) string {
	sum := sha256.Sum256(body)
	return AlertBodyKeyPrefix + hex.EncodeToString(sum[:alertBodyDigestBytes])
}

// AlertBatchDeliveryKey names the delivery of batch id.
func AlertBatchDeliveryKey(id int64) string { return AlertBatchKeyPrefix + strconv.FormatInt(id, 10) }

// Alerts is an Alertmanager delivery's content: a notification, or a
// batch.
type Alerts struct {
	Notification *alert.Notification
	Batch        *AlertBatch
}

// AlertBatch is a batch of causes for one triage run: its id, the Gordon
// task whose run it is, that task's project and the cause keys.
type AlertBatch struct {
	ID      int64    `json:"id"`
	Task    int64    `json:"task"`
	Project string   `json:"project"`
	Causes  []string `json:"causes"`
}

// Validate refuses a batch a run cannot be named or prompted from.
func (b AlertBatch) Validate() error {
	switch {
	case b.ID <= 0, b.Task <= 0:
		return fmt.Errorf("%w: alert batch %d of task %d", ErrMalformed, b.ID, b.Task)
	case !projectName.MatchString(b.Project):
		return fmt.Errorf("%w: alert batch project %q", ErrMalformed, b.Project)
	case len(b.Causes) == 0:
		return fmt.Errorf("%w: alert batch %d has no causes", ErrMalformed, b.ID)
	}
	for _, c := range b.Causes {
		if _, _, _, ok := alert.ParseCauseKey(c); !ok {
			return fmt.Errorf("%w: alert batch cause %q", ErrMalformed, c)
		}
	}
	return nil
}

// ParseAlertmanager parses a stored Alertmanager delivery: Gordon's own
// batch when it carries the synthetic batch header (the receiver never
// stores that header), else a notification the receiver sanitized.
func ParseAlertmanager(d Delivery) (Event, error) {
	if d.Header(SyntheticHeader) == SyntheticAlertBatch {
		var b AlertBatch
		if err := json.Unmarshal(d.Body, &b); err != nil {
			return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
		}
		if err := b.Validate(); err != nil {
			return Event{}, err
		}
		key := AlertBatchDeliveryKey(b.ID)
		return Event{Source: SourceAlertmanager, Kind: AlertBatchKind, DeliveryKey: key, RequestKey: key,
			InboxID: d.InboxID, Alerts: &Alerts{Batch: &b}}, nil
	}
	n, err := alert.Decode(d.Body)
	if err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	return Event{Source: SourceAlertmanager, Kind: AlertNotification, DeliveryKey: AlertDeliveryKey(d.Body),
		InboxID: d.InboxID, Alerts: &Alerts{Notification: &n}}, nil
}
