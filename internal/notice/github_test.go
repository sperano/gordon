package notice

import (
	"encoding/json"
	"os"
	"testing"
)

// githubTexts are the exact GitHub notice texts, first printed by the
// scripts Gordon replaced (hollingsworth bf043be, helm/kelos/scripts:
// cap_review_rounds.py).
func githubTexts(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/github_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGitHubTextsGolden(t *testing.T) {
	want := githubTexts(t)
	got := map[string]string{
		"cap_many":         ReviewCapText([]string{"gordon-cole-ai[bot]", "cubic-dev-ai[bot]"}, 50, "/gordon"),
		"cap_one":          ReviewCapText([]string{"cubic-dev-ai[bot]"}, 1, "/gordon"),
		"suggestions_many": SuggestionsCapText(4, "/gordon"),
		"suggestions_one":  SuggestionsCapText(1, "/gordon"),
		"review_unfinished_public": ReviewUnfinishedText(ReviewUnfinishedInfo{Task: "grdn-41-gordon-pr-review-chal-7-0123abcd",
			Check: "review/pr-challenger", Trigger: "/gordon", Namespace: "kelos-agents"}),
		"review_unfinished_private": ReviewUnfinishedText(ReviewUnfinishedInfo{Task: "grdn-41-gordon-pr-review-chal-7-0123abcd",
			Check: "review/pr-challenger", Trigger: "/gordon", Namespace: "kelos-agents",
			TaskURL: "https://gordon.example/tasks/41"}),
	}
	if len(got) != len(want) {
		t.Fatalf("%d texts, the goldens have %d", len(got), len(want))
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s:\n got %q\nwant %q", k, got[k], w)
		}
	}
}

func TestCapNoticesRecognised(t *testing.T) {
	cases := []struct {
		name, text      string
		cap, suggestion bool
	}{
		{"cap marker", ReviewCapText([]string{"b"}, 2, "/gordon"), true, false},
		{"suggestions marker", SuggestionsCapText(2, "/gordon"), false, true},
		{"cap before markers", "This pull request has reached its review-bot round limit: ...", true, false},
		{"suggestions before markers", "THIS PULL REQUEST HAS REACHED ITS FIX-SUGGESTIONS ROUND LIMIT", false, true},
		// A marked notice of another kind quoting the phrase is not a cap.
		{"other marker", "HAS REACHED ITS REVIEW-BOT ROUND LIMIT " + "<!-- kelos:start task=pr-followup-x-1-c2 -->", false, false},
		{"plain", "thanks", false, false},
	}
	for _, c := range cases {
		if got := ReviewCapPosted(c.text); got != c.cap {
			t.Errorf("%s: ReviewCapPosted = %v", c.name, got)
		}
		if got := SuggestionsCapPosted(c.text); got != c.suggestion {
			t.Errorf("%s: SuggestionsCapPosted = %v", c.name, got)
		}
	}
}
