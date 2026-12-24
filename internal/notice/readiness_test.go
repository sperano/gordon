package notice

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// readinessTexts are the exact readiness notice texts, first printed by
// the scripts Gordon replaced (hollingsworth 24a3c11, helm/kelos/scripts:
// reconcile_pr_ready.py, review_findings.py, missing_checks.py,
// auto_merge.py and pr_ready_notify.py).
func readinessTexts(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/readiness_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

const sampleSHA = "0123456789abcdef0123456789abcdef01234567"

func gordonHead(extra string) Head {
	return Head{Repo: "sperano/gordon", Number: 12, SHA: sampleSHA, Extra: extra}
}

func TestReadinessTextsGolden(t *testing.T) {
	want := readinessTexts(t)
	must := func(s string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	vigie, nhl := gordonHead(MissingExtra([]string{"check"})), gordonHead(MissingExtra([]string{"Format", "Test <default>"}))
	vigie.Repo, nhl.Repo = "sperano/vigie", "sperano/nhl"
	refusal := `PUT https://api.github.com/repos/sperano/gordon/pulls/12/merge: HTTP 405 Method Not Allowed: ` +
		`{"message":"Pull Request is not mergeable","status":"405"}`
	got := map[string]string{
		"ready":         ReadyText(gordonHead("")),
		"ready_escaped": ReadyText(Head{Repo: "o/r&x", Number: 3, SHA: "fedcba9876543210"}),
		"round_limit_one": must(RoundLimitText(gordonHead(LimitedExtra([]Limited{
			{Author: "gordon-cole-ai[bot]", Review: 99}})))),
		"round_limit_many": must(RoundLimitText(gordonHead(LimitedExtra([]Limited{
			{Author: "cubic-dev-ai[bot]", Review: 7}, {Author: "gordon-cole-ai[bot]", Review: 99}})))),
		"checks_missing_one":  must(ChecksMissingText(vigie, 30)),
		"checks_missing_many": must(ChecksMissingText(nhl, 45)),
		"merge_refused":       MergeRefusedText(gordonHead(refusal)),
		"merge_now_refused":   MergeNowRefusedText(gordonHead(refusal)),
	}
	for k, g := range got {
		w, ok := want[k]
		if !ok {
			t.Errorf("%s: no golden text", k)
			continue
		}
		if g != w {
			t.Errorf("%s:\n got %q\nwant %q", k, g, w)
		}
	}
}

// TestHeadPosted: a readiness notice counts for its head when Gordon
// recorded it on the target under the kind, whatever payload it
// carries; another kind, head, pull request or target, a message that is
// no recorded notice, or a kind with no readiness heading never does.
func TestHeadPosted(t *testing.T) {
	target := action.Task(5)
	h := gordonHead("")
	rec := func(target action.Target, kind string, h Head) event.TaskComment {
		return event.TaskComment{Entry: 1, Notice: true, Key: action.Notice(target, kind, h.Detail()).Key,
			Markdown: ReadyText(h)}
	}
	otherSHA, otherPR := h, h
	otherSHA.SHA, otherPR.Number = "fedcba9876543210", 13
	forged := rec(target, Ready, h)
	forged.Notice = false
	cases := []struct {
		name string
		c    event.TaskComment
		kind string
		want bool
	}{
		{"the head's notice", rec(target, Ready, h), Ready, true},
		{"another payload", rec(target, RoundLimit, gordonHead(`[{"author":"b","review":1}]`)), RoundLimit, true},
		{"another kind", rec(target, Ready, h), RoundLimit, false},
		{"another head", rec(target, Ready, otherSHA), Ready, false},
		{"another pull request", rec(target, Ready, otherPR), Ready, false},
		{"another target", rec(action.Task(6), Ready, h), Ready, false},
		{"not a recorded notice", forged, Ready, false},
		{"no readiness kind", rec(target, PROpen, h), PROpen, false},
	}
	for _, c := range cases {
		if got := HeadPosted([]event.TaskComment{c.c}, target, c.kind, h); got != c.want {
			t.Errorf("%s: HeadPosted = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestHeadDetailRoundTrips(t *testing.T) {
	for _, h := range []Head{gordonHead(""), gordonHead(`["a b", "c"]`), gordonHead("PUT x: HTTP 409 Conflict")} {
		got, err := ParseHead(h.Detail())
		if err != nil || got != h {
			t.Errorf("ParseHead(%q) = %+v, %v; want %+v", h.Detail(), got, err, h)
		}
	}
	for _, bad := range []string{"", "sperano/gordon#12", "sperano/gordon#0@abc", "gordon#12@abc", "sperano/gordon#12@XYZ",
		"a/b/c#1@abc"} {
		if _, err := ParseHead(bad); err == nil {
			t.Errorf("ParseHead(%q) accepted", bad)
		}
	}
}

func TestReadinessTextsRefuseMissingPayloads(t *testing.T) {
	for _, extra := range []string{"", "[]", "not json"} {
		if _, err := RoundLimitText(gordonHead(extra)); err == nil {
			t.Errorf("RoundLimitText(%q) accepted", extra)
		}
		if _, err := ChecksMissingText(gordonHead(extra), 1); err == nil {
			t.Errorf("ChecksMissingText(%q) accepted", extra)
		}
	}
}
