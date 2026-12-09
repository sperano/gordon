package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
)

func TestReviewerReadsTheVerdictLine(t *testing.T) {
	cases := map[string]string{
		"approve":            "**Review verdict: approve** (review/pr-challenger)\n\nNo finding worth raising.",
		"suggestions":        "**Review verdict: suggestions** (review/idiomatic-go)\n\n1 finding.",
		"blocking":           "**Review verdict: blocking** (review/idiomatic-svelte)",
		"not the first line": "Summary\n**Review verdict: approve** (review/pr-challenger)",
		"no check":           "**Review verdict: approve**",
		"bare reviewer":      "**Review verdict: approve** (pr-challenger)",
		"another bot":        "**2 issues found** across 3 files",
		"quoted mid-line":    "see **Review verdict: approve** (review/pr-challenger)",
		"empty":              "",
	}
	want := map[string]string{
		"approve":            "review/pr-challenger",
		"suggestions":        "review/idiomatic-go",
		"blocking":           "review/idiomatic-svelte",
		"not the first line": "review/pr-challenger",
	}
	for name, body := range cases {
		if got := store.Reviewer(body); got != want[name] {
			t.Errorf("%s: Reviewer = %q, want %q", name, got, want[name])
		}
	}
}
