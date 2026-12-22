package route_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const triageProfile = "cluster-triage"

// triageRouter is the default router with the alert triage on for
// hollingsworth.
func triageRouter() route.Router {
	r := router()
	r.Config.Profiles[triageProfile] = profile.Profile{ServiceAccount: "kelos-triage", ReadOnly: true,
		Capabilities: []profile.Capability{profile.GitHubReadOnly, profile.ClusterRead}}
	r.Config.AlertTriage = &profile.AlertTriage{Project: "hollingsworth", Variant: "claude-opus", Effort: "high",
		Profile: triageProfile}
	return r
}

func notificationDelivery(t *testing.T, alerts ...alert.Alert) event.Delivery {
	t.Helper()
	body, err := alert.Encode(alert.Notification{Alerts: alerts})
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceAlertmanager, Body: body}
}

func batchDelivery(t *testing.T, b event.AlertBatch) event.Delivery {
	t.Helper()
	body, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceAlertmanager, Body: body,
		Headers: map[string]string{event.SyntheticHeader: event.SyntheticAlertBatch}}
}

var crashLooping = alert.Alert{Status: alert.Firing, Name: "KubePodCrashLooping", Severity: "warning",
	Labels: map[string]string{"namespace": "kelos-agents", "pod": "web-7d9c5b6f4-x2k9p"}, Fingerprint: "0123456789abcdef",
	StartsAt: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}

func TestAlertNotificationRecordsItsAlertsUnderTheirCauses(t *testing.T) {
	d := notificationDelivery(t, crashLooping)
	dec := triageRouter().DecideAuthenticated(d, route.State{}, replay.Ledger{})
	if dec.Outcome != route.Act || len(dec.Families) != 1 || dec.Families[0].Family != run.AlertIntake ||
		dec.Families[0].Reason != route.ReasonAlertsRecorded {
		t.Fatalf("decision %+v", dec)
	}
	if dec.Alerts == nil || len(dec.Alerts.Alerts) != 1 || dec.Alerts.Alerts[0].Cause != "alert/KubePodCrashLooping/kelos-agents/web" ||
		dec.Alerts.Alerts[0].Fingerprint != crashLooping.Fingerprint {
		t.Fatalf("alerts %+v", dec.Alerts)
	}
	if dec.DeliveryKey != event.AlertDeliveryKey(d.Body) {
		t.Errorf("delivery key %q", dec.DeliveryKey)
	}
}

func TestAlertNotificationIgnoredWithTheTriageOff(t *testing.T) {
	dec := router().DecideAuthenticated(notificationDelivery(t, crashLooping), route.State{}, replay.Ledger{})
	if dec.Outcome != route.Ignore || dec.Alerts != nil || dec.Families[0].Reason != route.ReasonAlertTriageOff {
		t.Fatalf("decision %+v", dec)
	}
}

func TestAlertNotificationRedeliveryIsADuplicate(t *testing.T) {
	d := notificationDelivery(t, crashLooping)
	dec := triageRouter().DecideAuthenticated(d, route.State{},
		replay.Ledger{Deliveries: []string{event.AlertDeliveryKey(d.Body)}})
	if dec.Outcome != route.Duplicate || dec.Alerts != nil {
		t.Fatalf("decision %+v", dec)
	}
}

var sampleBatch = event.AlertBatch{ID: 41, Task: 900, Project: "hollingsworth",
	Causes: []string{"alert/KubePodCrashLooping/kelos-agents/web"}}

func TestAlertBatchDispatchesItsTriageRun(t *testing.T) {
	dec := triageRouter().DecideAuthenticated(batchDelivery(t, sampleBatch), route.State{}, replay.Ledger{})
	if dec.Outcome != route.Dispatch || len(dec.Families) != 1 {
		t.Fatalf("decision %+v", dec)
	}
	fd := dec.Families[0]
	if fd.Family != run.AlertTriage || len(fd.Runs) != 1 || len(fd.Actions) != 1 {
		t.Fatalf("family %+v", fd)
	}
	rn := fd.Runs[0]
	if rn.Name != "grdn-900-hollingsworth-triage-b41" || rn.Branch != "" {
		t.Errorf("run %q on %q", rn.Name, rn.Branch)
	}
	if p := rn.Profile; p.Mode != profile.ModeTriage || p.Profile != triageProfile || p.Effort != "high" || !p.ReadOnly {
		t.Errorf("profile %+v", p)
	}
	want := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, rn.Name), "")
	if fd.Actions[0].Key != want.Key {
		t.Errorf("action %+v, want %+v", fd.Actions[0], want)
	}
	sc := dec.StatusChange
	if sc == nil || sc.TaskID != 900 || sc.Status != route.StatusRunning || len(sc.From) != 1 || sc.From[0] != route.StatusBacklog {
		t.Errorf("status change %+v, want the backlog task running", sc)
	}
}

func TestAlertBatchRefusals(t *testing.T) {
	writing := triageRouter()
	writing.Config.AlertTriage.Profile = profiletest.ProfileDefault
	active := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-900-hollingsworth-triage-b41", Active: true}}}
	cases := map[string]struct {
		r       route.Router
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		"triage off":       {router(), replay.Ledger{}, route.Ignore, route.ReasonAlertTriageOff},
		"run already live": {triageRouter(), active, route.Duplicate, route.ReasonRunActive},
		"writing profile":  {writing, replay.Ledger{}, route.Reject, profile.CodeReadOnlyViolation},
	}
	for name, c := range cases {
		dec := c.r.DecideAuthenticated(batchDelivery(t, sampleBatch), route.State{}, c.led)
		fd := dec.Families[0]
		if fd.Outcome != c.outcome || fd.Reason != c.reason || len(fd.Runs) != 0 || dec.StatusChange != nil {
			t.Errorf("%s: %s %s with %d runs, status %+v; want %s %s and nothing", name, fd.Outcome, fd.Reason,
				len(fd.Runs), dec.StatusChange, c.outcome, c.reason)
		}
	}
}

func TestAlertBatchFromAWebhookIsANotification(t *testing.T) {
	// A body shaped as a batch without Gordon's synthetic header is read
	// as a notification, which it is not: refused, never dispatched.
	d := batchDelivery(t, sampleBatch)
	d.Headers = nil
	dec := triageRouter().DecideAuthenticated(d, route.State{}, replay.Ledger{})
	if dec.Outcome != route.Reject || dec.Reason != route.ReasonMalformed {
		t.Fatalf("decision %+v, want a malformed reject", dec)
	}
}
