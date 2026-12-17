package notice

import (
	"encoding/json"
	"os"
	"testing"
)

// restart_texts.json holds the exact restart notice texts for these
// inputs, first printed by the script Gordon replaced
// (limit_reaper.restarted_comment and gave_up_comment, Hollingsworth
// helm/kelos/scripts at e60c284).
func TestRestartTextsGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/restart_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"restart_link": RestartText(RestartInfo{Stopped: "vikunja-vigie-claude-opus-12", Restart: "vikunja-vigie-claude-opus-12-retry1",
			LimitType: "five_hour<x>", Attempt: 1, Max: 3, TaskURL: "https://gordon.example/tasks/41"}),
		"restart_bare": RestartText(RestartInfo{Stopped: "pr-followup-vigie-4-r9-retry1", Restart: "pr-followup-vigie-4-r9-retry2",
			Attempt: 2, Max: 3}),
		"gave_up":      GaveUpText("vikunja-vigie-claude-opus-12", "five_hour<x>", 3),
		"gave_up_bare": GaveUpText("pr-followup-vigie-4-r9-retry1", "", 1),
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
