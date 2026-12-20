package notice

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// alert_texts.json holds the exact alert notice texts for these inputs.
func TestAlertTextsGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/alert_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	winter := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"fired":        AlertFiredText("alert/KubePodCrashLooping/kelos-agents/web", winter, 3),
		"fired_summer": AlertFiredText("alert/HostDown/-/macmini0:9100", time.Date(2026, 7, 4, 12, 30, 0, 0, time.UTC), 2),
		"resolved":     AlertResolvedText("alert/KubePodCrashLooping/kelos-agents/web", winter.Add(30*time.Minute)),
		"limit":        AlertLimitText(12, 3),
		"summary": AlertSummaryText("https://gordon.example/", false, []AlertCauseOutcome{
			{Cause: "alert/EtcdMetricsDown/kube-system/etcd", Filed: []AlertBatchTask{
				{ID: 41, Project: "hollingsworth", Title: "etcd: metrics endpoint down"},
				{ID: 42, Project: "gordon", Title: "Gordon [actions] stuck"}}},
			{Cause: "alert/GordonActionsStuck/gordon/gordon-worker", Open: []AlertBatchTask{
				{ID: 7, Project: "gordon", Title: "Actions stuck"}}},
			{Cause: "alert/HostDown/-/macmini0:9100"},
		}),
		"summary_failed": AlertSummaryText("", true, []AlertCauseOutcome{
			{Cause: "alert/NodeDown/-/node1", Filed: []AlertBatchTask{{ID: 9, Project: "hollingsworth", Title: "node1 down"}}},
		}),
		"batch_done_nothing": AlertBatchDoneText(true),
		"batch_done_closed":  AlertBatchDoneText(false),
	}
	if len(cases) != len(l) {
		t.Fatalf("%d cases for %d golden texts", len(cases), len(l))
	}
	for key, got := range cases {
		if got != l[key] {
			t.Errorf("%s:\n got %s\nwant %s", key, got, l[key])
		}
	}
}
