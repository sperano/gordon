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
