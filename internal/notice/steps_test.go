package notice

import (
	"encoding/json"
	"os"
	"testing"
)

func TestStepLineCommand(t *testing.T) {
	cases := []struct {
		s    StepLine
		want string
	}{
		{StepLine{Recipe: "onboard"}, "just onboard"},
		{StepLine{Recipe: "onboard", Args: []string{"env=prod", "k=v"}, AfterApp: "app"}, "just onboard env=prod k=v"},
	}
	for _, c := range cases {
		if got := c.s.Command(); got != c.want {
			t.Errorf("Command() = %q, want %q", got, c.want)
		}
	}
}

func stepsCases() map[string]string {
	merge := StepsMerge{PR: "sperano/vigie#12", SHA: "0123456789abcdef"}
	steps := []StepLine{
		{Recipe: "onboard", Args: []string{"env=prod", "k=v"}},
		{Recipe: "sync", AfterApp: "vigie"},
	}
	return map[string]string{
		"waiting":            StepsWaitingText(merge, steps, "/gordon run-steps"),
		"failed":             StepsFailedText(merge, 2, 2, steps[1], "/gordon run-steps"),
		"done":               StepsDoneText(merge, 2),
		"waiting_no_link":    StepsWaitingText(StepsMerge{PR: "a<b>&c", SHA: "abc"}, steps[:1], "/gordon run-steps"),
		"done_short_sha":     StepsDoneText(StepsMerge{PR: "sperano/vigie#12", SHA: "01234567"}, 1),
		"done_long_sha_edge": StepsDoneText(StepsMerge{PR: "sperano/vigie#12", SHA: "012345678"}, 1),
	}
}

// steps_texts.json holds the exact post-merge steps notice texts, pinned
// like the others because vigie and sillage read notices.
func TestStepsTextsGolden(t *testing.T) {
	cases := stepsCases()
	b, err := os.ReadFile("testdata/steps_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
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
