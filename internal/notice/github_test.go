package notice

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// githubTexts are the exact GitHub notice texts, first printed by the
// scripts Gordon replaced (hollingsworth bf043be, helm/kelos/scripts:
// announce_github_start.py and cap_review_rounds.py).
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
		"start_full": PRStartText(PRStartInfo{Task: "pr-followup-gordon-12-r345", Model: "claude-opus-5-5", Effort: "high",
			TaskURL: "https://gordon.example/tasks/41"}),
		"start_bare":       PRStartText(PRStartInfo{Task: "pr-followup-gordon-12-c99"}),
		"start_conflict":   PRStartText(PRStartInfo{Task: "pr-conflict-0123abcd-7-89abcdef-01234567", Model: "m"}),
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

func TestPRStartTextPicksTheConflictOpenerAndLineByName(t *testing.T) {
	cases := map[string][]string{
		"pr-conflict-0123abcd-7-89abcdef-01234567":                      ConflictStartedLines,
		"pr-conflict-0123abcd-7-89abcdef-01234567-retry1":               ConflictStartedLines,
		"vik-1809-gordon-pr-conflict-7-89abcdef-01234567":               ConflictStartedLines,
		"vik-1809-maurice-web-pr-conflict-970-89abcdef-01234567-retry2": ConflictStartedLines,
		"pr-0123abcd-conflict-7-89abcdef-01234567":                      ConflictStartedLines,
		"pr-0123abcd-conflict-7-89abcdef-01234567-retry1":               ConflictStartedLines,
		"vik-1809-gordon-conflict-7-89abcdef-01234567":                  ConflictStartedLines,
		"notask-0123abcd-conflict-7-89abcdef-01234567":                  ConflictStartedLines,
		"notask-0123abcd-conflict-7-89abcdef-01234567-retry1":           ConflictStartedLines,
		"vik-1809-9ea53e0a-conflict-970-89abcdef-01234567-retry2":       ConflictStartedLines,
		"notask-0123abcd-conflict-7-89abcdef":                           PRFollowUpStartedLines,
		"notask-gordon-followup-7-cmt4":                                 PRFollowUpStartedLines,
		"vik-1809-maurice-web-conflict-970-89abcdef-01234567-retry2":    ConflictStartedLines,
		"vik-1809-gordon-conflict-7-89abcdef":                           PRFollowUpStartedLines,
		"pr-0123abcd-conflict-7-89abcdef-01234567-extra":                PRFollowUpStartedLines,
		"pr-gordon-followup-7-cmt4":                                     PRFollowUpStartedLines,
		"vik-5-gordon-followup-7-rev9":                                  PRFollowUpStartedLines,
		"pr-followup-gordon-12-cmt99":                                   PRFollowUpStartedLines,
		"vik-1809-gordon-pr-conflict-7-89abcdef":                        PRFollowUpStartedLines,
		"vik-1809-gordon-pr-conflict-7-89abcdef-01234567-extra":         PRFollowUpStartedLines,
		"xvik-1809-gordon-pr-conflict-7-89abcdef-01234567":              PRFollowUpStartedLines,
		"task-90-gordon-conflict-7-89abcdef-01234567":                   ConflictStartedLines,
		"task-90-9ea53e0a-conflict-970-89abcdef-01234567-retry2":        ConflictStartedLines,
		"task-90-gordon-followup-7-rev9":                                PRFollowUpStartedLines,
		"xtask-90-gordon-conflict-7-89abcdef-01234567":                  PRFollowUpStartedLines,
		"grdn-90-gordon-conflict-7-89abcdef-01234567":                   ConflictStartedLines,
		"grdn-90-9ea53e0a-conflict-970-89abcdef-01234567-retry2":        ConflictStartedLines,
		"grdn-90-gordon-followup-7-rev9":                                PRFollowUpStartedLines,
		"xgrdn-90-gordon-conflict-7-89abcdef-01234567":                  PRFollowUpStartedLines,
	}
	for name, pool := range cases {
		paragraphs := strings.Split(PRStartText(PRStartInfo{Task: name}), "\n\n")
		if !slices.Contains(pool, paragraphs[0]) {
			t.Errorf("%s: opener %q, want one of %q", name, paragraphs[0], pool)
		}
		resolving := paragraphs[1] == ConflictResolvingLine
		if conflict := slices.Equal(pool, ConflictStartedLines); resolving != conflict {
			t.Errorf("%s: second paragraph %q, resolving line expected %v", name, paragraphs[1], conflict)
		}
	}
}
