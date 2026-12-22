package dispatch_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The sample alert batch: batch 41 of Gordon task 900 in hollingsworth.
const (
	alertBatchID   = 41
	alertBatchTask = 900
	triageProfile  = "cluster-triage"
)

var alertCauses = []string{"alert/KubePodCrashLooping/kelos-agents/web", "alert/HostDown/-/macmini0:9100"}

// triageRouting is the routing defaults with the alert triage on for
// hollingsworth, its runs read-only as kelos-triage.
func triageRouting() profile.Config {
	c := profiletest.Defaults()
	c.Profiles[triageProfile] = profile.Profile{ServiceAccount: "kelos-triage", ReadOnly: true,
		Capabilities: []profile.Capability{profile.GitHubReadOnly, profile.ClusterRead}}
	c.AlertTriage = &profile.AlertTriage{Project: "hollingsworth", Variant: "claude-opus", Profile: triageProfile}
	return c
}

// alertBatch is the alert pass's delivery of the sample batch.
func alertBatch(id int64) sample {
	body, _ := json.Marshal(event.AlertBatch{ID: id, Task: alertBatchTask, Project: "hollingsworth", Causes: alertCauses})
	return sample{delivery: event.Delivery{Source: event.SourceAlertmanager, Body: body,
		Headers: map[string]string{event.SyntheticHeader: event.SyntheticAlertBatch}}}
}

func TestAlertTriageTaskMatchesItsGolden(t *testing.T) {
	b := dispatch.Builder{Routing: triageRouting(), Config: fixture(t)}
	rn, _ := preparedBy(t, b, alertBatch(alertBatchID), run.AlertTriage)
	if rn.Task == nil {
		t.Fatal("run has no Task")
	}
	want, err := os.ReadFile(filepath.Join("testdata", "tasks", "alert-triage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Metadata struct{ Name string } `json:"metadata"`
	}
	if err := json.Unmarshal(want, &meta); err != nil {
		t.Fatal(err)
	}
	if rn.Name != "grdn-900-hollingsworth-triage-b41" || rn.Task.Metadata.Name != meta.Metadata.Name {
		t.Fatalf("name %q (Task %q), golden %q", rn.Name, rn.Task.Metadata.Name, meta.Metadata.Name)
	}
	matchBuiltGoldenWith(t, b, "alert-triage", alertBatch(alertBatchID), run.AlertTriage, profile.ModeTriage)
	for _, line := range []string{"- `alert/KubePodCrashLooping/kelos-agents/web`\n- `alert/HostDown/-/macmini0:9100`",
		"batch 41 (Gordon task 900)"} {
		if !strings.Contains(rn.Task.Spec.Prompt, line) {
			t.Errorf("prompt %q lacks %q", rn.Task.Spec.Prompt, line)
		}
	}
	if rn.Profile.ServiceAccount != "kelos-triage" || !rn.Profile.ReadOnly || rn.Profile.Workspace != "hollingsworth-readonly" {
		t.Errorf("profile %+v, want kelos-triage on the read-only Workspace", rn.Profile)
	}
}

func TestAlertTriageRefusedWithoutItsTemplate(t *testing.T) {
	cfg := fixture(t)
	delete(cfg.Families, run.AlertTriage)
	fd := decided(t, dispatch.Builder{Routing: triageRouting(), Config: cfg}, alertBatch(alertBatchID), run.AlertTriage)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoTemplate || len(fd.Runs) != 0 ||
		len(fd.Actions) != 0 {
		t.Errorf("decision %s %s with %d runs, %d actions; want a reject naming the missing template",
			fd.Outcome, fd.Reason, len(fd.Runs), len(fd.Actions))
	}
}

// TestAlertTriageRefusedWithoutItsBatch prepares the run the router
// decided for batch 41 with an event carrying no batch, or batch 42:
// either is refused, with no Task.
func TestAlertTriageRefusedWithoutItsBatch(t *testing.T) {
	b := dispatch.Builder{Routing: triageRouting(), Config: fixture(t)}
	s := alertBatch(alertBatchID)
	for name, edit := range map[string]func(*event.Event){
		"no batch":      func(ev *event.Event) { ev.Alerts.Batch = nil },
		"no alerts":     func(ev *event.Event) { ev.Alerts = nil },
		"another batch": func(ev *event.Event) { ev.Alerts.Batch.ID = alertBatchID + 1 },
	} {
		dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
		ev, err := event.Parse(s.delivery)
		if err != nil {
			t.Fatal(err)
		}
		edit(&ev)
		p := dispatch.Preparer{Builder: b, Transcripts: &fakeTranscripts{t: sampleTranscript()}}
		p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
		if len(dec.Families) != 1 {
			t.Fatalf("%s: families %+v, want the alert triage alone", name, dec.Families)
		}
		fd := dec.Families[0]
		if fd.Family != run.AlertTriage || fd.Outcome != route.Reject ||
			fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoBatch || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
			t.Errorf("%s: decision %s %s %s with %d runs, %d actions; want a reject naming the missing batch",
				name, fd.Family, fd.Outcome, fd.Reason, len(fd.Runs), len(fd.Actions))
		}
	}
}

func TestAlertLines(t *testing.T) {
	got := dispatch.AlertLines(alertCauses)
	want := "- `alert/KubePodCrashLooping/kelos-agents/web`\n- `alert/HostDown/-/macmini0:9100`"
	if got != want {
		t.Errorf("lines %q, want %q", got, want)
	}
	if got := dispatch.AlertLines(nil); got != "" {
		t.Errorf("no causes %q, want empty", got)
	}
}
