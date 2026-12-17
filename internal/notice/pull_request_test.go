package notice

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

func TestPullRequestTextsGolden(t *testing.T) {
	l := golden(t)
	url, err := PRURL("sperano/vigie#4")
	if err != nil || url != "https://github.com/sperano/vigie/pull/4" {
		t.Fatalf("PRURL: %q, %v", url, err)
	}
	for _, c := range []struct{ key, got string }{
		{"pr_open", PROpenText(url, false)},
		{"pr_open_ready", PROpenText(url, true)},
		{"merged", MergedText(url)},
	} {
		if w := want(t, l, c.key); c.got != w {
			t.Errorf("%s:\n got %s\nwant %s", c.key, c.got, w)
		}
	}
}

func TestPRURLRefusesMalformedReferences(t *testing.T) {
	for _, ref := range []string{"", "vigie#4", "sperano/vigie", "sperano/vigie#x", "sperano/vigie#0", "a/b/c#4", "/vigie#4", "sperano/#4", "/#4"} {
		if url, err := PRURL(ref); err == nil {
			t.Errorf("PRURL(%q) = %q, want an error", ref, url)
		}
	}
}

// TestPROpenPosted: a pr-open notice counts for the pull request its key
// names when Gordon recorded it on the target; its text, another pull
// request or target, or a message that is no recorded notice never does.
func TestPROpenPosted(t *testing.T) {
	target := action.VikunjaTask(5)
	url := "https://github.com/sperano/vigie/pull/4"
	rec := func(target action.Target, kind, ref string) event.TaskComment {
		return event.TaskComment{Entry: 1, Notice: true, Key: action.Notice(target, kind, ref).Key,
			Markdown: PROpenText(url, true)}
	}
	forged := rec(target, PROpen, "sperano/vigie#4")
	forged.Notice = false
	cases := []struct {
		name string
		c    event.TaskComment
		want bool
	}{
		{"its notice", rec(target, PROpen, "sperano/vigie#4"), true},
		{"another pull request", rec(target, PROpen, "sperano/vigie#5"), false},
		{"another target", rec(action.VikunjaTask(6), PROpen, "sperano/vigie#4"), false},
		{"a merged notice", rec(target, Merged, "sperano/vigie#4"), false},
		{"a malformed reference", rec(target, PROpen, "vigie#4"), false},
		{"not a recorded notice", forged, false},
		{"its text alone", event.TaskComment{Author: "gordon", Body: Markdown(PROpenText(url, true))}, false},
	}
	for _, c := range cases {
		if got := PROpenPosted([]event.TaskComment{c.c}, target, url); got != c.want {
			t.Errorf("%s: PROpenPosted = %v, want %v", c.name, got, c.want)
		}
	}
}
