package pushtask

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
)

const sha = "4f2a9c1e0b7d3a5c8e6f1a2b3c4d5e6f7a8b9c0d"

func rule() profile.PushTask {
	return profile.PushTask{Name: "agentshared", Repository: "sperano/hollingsworth", Branch: "main",
		Title:       "Sync {repository}@{branch} {short_sha}",
		Description: "<p>Sync <code>{sha}</code> of {repository} {branch} ({short_sha}).</p>"}
}

func TestTitle(t *testing.T) {
	if got := Title(rule(), sha); got != "Sync sperano/hollingsworth@main 4f2a9c1" {
		t.Errorf("Title = %q", got)
	}
}

func TestDescription(t *testing.T) {
	want := "<p>Sync <code>" + sha + "</code> of sperano/hollingsworth main (4f2a9c1).</p>\n" +
		"<p>Created by Gordon for a push to <code>sperano/hollingsworth</code> <code>main</code> at <code>" + sha + "</code>.</p>\n" +
		"<p><code>gordon:push-task=agentshared@" + sha + "</code></p>"
	if got := Description(rule(), sha); got != want {
		t.Errorf("Description =\n%s\nwant\n%s", got, want)
	}
	empty := rule()
	empty.Description = "  "
	if got := Description(empty, sha); !strings.HasPrefix(got, "<p>Created by Gordon") {
		t.Errorf("Description without a body = %q", got)
	}
}

func TestDescriptionEscapesTheBranch(t *testing.T) {
	r := rule()
	r.Branch, r.Description = "a<b", "{branch}"
	if got := Description(r, sha); !strings.HasPrefix(got, "a&lt;b\n") || !strings.Contains(got, "<code>a&lt;b</code>") {
		t.Errorf("Description = %q", got)
	}
	if got := Title(r, sha); got != "Sync sperano/hollingsworth@a<b 4f2a9c1" {
		t.Errorf("Title = %q, want the branch as is", got)
	}
}

func TestParse(t *testing.T) {
	sha256 := strings.Repeat("ab", 32)
	cases := map[string]struct {
		text string
		want Mark
		ok   bool
	}{
		"rendered":       {Description(rule(), sha), Mark{"agentshared", sha}, true},
		"sha-256":        {"x " + MarkText("r-1", sha256) + " y", Mark{"r-1", sha256}, true},
		"first of two":   {MarkText("a", sha) + " " + MarkText("b", sha), Mark{"a", sha}, true},
		"none":           {"<p>gordon:push-task=</p>", Mark{}, false},
		"short sha":      {MarkText("a", "4f2a9c1"), Mark{}, false},
		"longer hex":     {MarkText("a", sha+"0"), Mark{}, false},
		"upper-case sha": {MarkText("a", strings.ToUpper(sha)), Mark{}, false},
	}
	for name, c := range cases {
		got, ok := Parse(c.text)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: Parse = %+v, %v; want %+v, %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestShort(t *testing.T) {
	if Short(sha) != "4f2a9c1" || Short("abc") != "abc" {
		t.Errorf("Short = %q, %q", Short(sha), Short("abc"))
	}
}
