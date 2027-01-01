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
		"cap_many":         ReviewCapText([]string{"gordon-cole-ai[bot]", "cubic-dev-ai[bot]"}, 50, "/gordon", ""),
		"cap_one":          ReviewCapText([]string{"cubic-dev-ai[bot]"}, 1, "/gordon", ""),
		"suggestions_many": SuggestionsCapText(4, "/gordon"),
		"suggestions_one":  SuggestionsCapText(1, "/gordon"),
		"review_unfinished_public": ReviewUnfinishedText(ReviewUnfinishedInfo{Task: "grdn-41-gordon-pr-review-chal-7-0123abcd",
			Check: "review/pr-challenger", Trigger: "/gordon", Namespace: "kelos-agents"}),
		"review_unfinished_private": ReviewUnfinishedText(ReviewUnfinishedInfo{Task: "grdn-41-gordon-pr-review-chal-7-0123abcd",
			Check: "review/pr-challenger", Trigger: "/gordon", Namespace: "kelos-agents",
			TaskURL: "https://gordon.example/tasks/41"}),
		"conflict_started":        ConflictStartedText("grdn-5-vigie-conflict-4-89abcdef-abc12345"),
		"ci_cap_many":             CICapText(50, "/gordon"),
		"ci_cap_one":              CICapText(1, "/gordon"),
		"cap_with_ci":             ReviewCapText([]string{"cubic-dev-ai[bot]"}, 2, "/gordon", ReviewCapWithCI),
		"cap_with_threads":        ReviewCapText([]string{"cubic-dev-ai[bot]"}, 2, "/gordon", ReviewCapWithThreads),
		"cap_with_ci_and_threads": ReviewCapText([]string{"cubic-dev-ai[bot]"}, 3, "/gordon", ReviewCapWithCIAndThreads),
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

// TestSuggestionsCapRecognised: a fix-suggestions cap notice is told by
// its phrase, in any case; a review-bot cap notice is not one.
func TestSuggestionsCapRecognised(t *testing.T) {
	cases := []struct {
		name, text string
		want       bool
	}{
		{"suggestions cap", SuggestionsCapText(2, "/gordon"), true},
		{"lower case", "this pull request has reached its fix-suggestions round limit", true},
		{"review-bot cap", ReviewCapText([]string{"b"}, 2, "/gordon", ""), false},
		{"plain", "thanks", false},
	}
	for _, c := range cases {
		if got := SuggestionsCapPosted(c.text); got != c.want {
			t.Errorf("%s: SuggestionsCapPosted = %v, want %v", c.name, got, c.want)
		}
	}
}
