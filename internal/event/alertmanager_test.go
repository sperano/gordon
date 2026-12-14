package event

import (
	"encoding/json"
	"errors"
	"testing"
)

func batchDelivery(t *testing.T, b any) Delivery {
	t.Helper()
	body, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return Delivery{Source: SourceAlertmanager, Body: body, InboxID: 7,
		Headers: map[string]string{SyntheticHeader: SyntheticAlertBatch}}
}

func TestParseAlertBatch(t *testing.T) {
	b := AlertBatch{ID: 41, Task: 900, Project: "hollingsworth", Causes: []string{"alert/HostDown/-/macmini0:9100"}}
	ev, err := Parse(batchDelivery(t, b))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != AlertBatchKind || ev.DeliveryKey != "alertmanager/batch/41" || ev.RequestKey != ev.DeliveryKey ||
		ev.InboxID != 7 || ev.Alerts == nil || ev.Alerts.Batch == nil || ev.Alerts.Batch.Task != 900 || ev.Scope() != "" {
		t.Fatalf("event %+v", ev)
	}
}

func TestParseAlertBatchRefusals(t *testing.T) {
	ok := AlertBatch{ID: 41, Task: 900, Project: "hollingsworth", Causes: []string{"alert/HostDown/-/macmini0:9100"}}
	edit := func(f func(*AlertBatch)) AlertBatch {
		b := ok
		b.Causes = append([]string(nil), ok.Causes...)
		f(&b)
		return b
	}
	cases := map[string]any{
		"no id":       edit(func(b *AlertBatch) { b.ID = 0 }),
		"no task":     edit(func(b *AlertBatch) { b.Task = 0 }),
		"bad project": edit(func(b *AlertBatch) { b.Project = "a b" }),
		"no causes":   edit(func(b *AlertBatch) { b.Causes = nil }),
		"bad cause":   edit(func(b *AlertBatch) { b.Causes = []string{"alert/A/ns/`rm`"} }),
		"not a batch": []int{1},
	}
	for name, b := range cases {
		if _, err := Parse(batchDelivery(t, b)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err %v, want ErrMalformed", name, err)
		}
	}
}

func TestParseAlertNotification(t *testing.T) {
	body := []byte(`{"alerts":[{"status":"firing","alertname":"HostDown","labels":{"instance":"macmini0:9100"},` +
		`"fingerprint":"0123456789abcdef","starts_at":"2026-12-13T10:00:00Z"}]}`)
	ev, err := Parse(Delivery{Source: SourceAlertmanager, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != AlertNotification || ev.DeliveryKey != AlertDeliveryKey(body) || ev.RequestKey != "" ||
		ev.Alerts.Notification == nil || len(ev.Alerts.Notification.Alerts) != 1 {
		t.Fatalf("event %+v", ev)
	}
	// Another synthetic kind is no batch: read as a notification.
	other := Delivery{Source: SourceAlertmanager, Body: body, Headers: map[string]string{SyntheticHeader: "requeue"}}
	ev, err = Parse(other)
	if err != nil {
		t.Fatalf("other synthetic kind: %v", err)
	}
	if ev.Kind != AlertNotification || ev.Alerts.Batch != nil || ev.Alerts.Notification == nil ||
		len(ev.Alerts.Notification.Alerts) != 1 {
		t.Errorf("other synthetic kind: event %+v, want the notification", ev)
	}
}

func TestAlertDeliveryKey(t *testing.T) {
	if got := AlertDeliveryKey([]byte("x")); got != "alertmanager/body/2d711642b726b04401627ca9fbac32f5" {
		t.Errorf("key %q", got)
	}
}
