package renovate

import (
	"strings"
	"testing"
)

func TestTitleAndSearch(t *testing.T) {
	u := Update{"opentofu/setup-opentofu", "v1", "v2"}
	if got, want := Title(u), "Major upgrade: opentofu/setup-opentofu v1 → v2"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
	if got, want := SearchText(u.Package), "Major upgrade: opentofu/setup-opentofu "; got != want || !strings.HasPrefix(Title(u), got) {
		t.Errorf("SearchText = %q, want %q, a prefix of the title", got, want)
	}
	if got, want := Mark("sperano/hollingsworth", u.Key()), "gordon:renovate-major=sperano/hollingsworth:opentofu/setup-opentofu@2"; got != want {
		t.Errorf("Mark = %q, want %q", got, want)
	}
}

func TestHasMark(t *testing.T) {
	mark := Mark("sperano/hollingsworth", "pkg@2")
	for desc, want := range map[string]bool{
		"<p><code>" + mark + "</code></p>":                            true,
		mark:                                                          true,
		"<p><code>" + mark + "0</code></p>":                           false,
		"<p>" + mark + "b</p>":                                        false,
		"<p>" + mark + "B</p>":                                        false,
		"<p>" + mark + ".1</p>":                                       false,
		"<p>" + mark + "-beta</p>":                                    false,
		"<p>" + mark + "+x</p>":                                       false,
		"<p>" + mark + "_x</p>":                                       false,
		"<p>" + mark + "0 then " + mark + " here</p>":                 true,
		"<p>" + Mark("sperano/hollingsworth", "pkg@3") + "</p>":       false,
		"<p>" + Mark("sperano/other", "pkg@2") + "</p>":               false,
		"<p>" + Mark("sperano/hollingsworth", "other-pkg@2") + "</p>": false,
		"": false,
	} {
		if got := HasMark(desc, mark); got != want {
			t.Errorf("HasMark(%q) = %v, want %v", desc, got, want)
		}
	}
	amp := Mark("o/r", "a&b@1")
	if !HasMark("<code>"+strings.ReplaceAll(amp, "&", "&amp;")+"</code>", amp) {
		t.Error("an escaped mark is not found")
	}
}

// TestDescriptionWithoutReleaseNotes: the real ubuntu body, which has
// no release notes.
func TestDescriptionWithoutReleaseNotes(t *testing.T) {
	pr := loadPR(t, "pr488.json")
	got := Description(PullRequest{Repository: "sperano/hollingsworth", Number: pr.Number, URL: pr.HTMLURL, Body: pr.Body},
		Updates(pr.Body)[0])
	want := `<p>Renovate proposes upgrading <code>ubuntu</code> from <code>24.04</code> to <code>26.04</code> in ` +
		`<a href="https://github.com/sperano/hollingsworth/pull/488">sperano/hollingsworth#488</a>.</p>` + "\n" +
		"<p>The pull request lists no release notes.</p>\n" +
		"<p><code>gordon:renovate-major=sperano/hollingsworth:ubuntu@26</code></p>"
	if got != want {
		t.Errorf("Description =\n%s\nwant\n%s", got, want)
	}
}

// TestDescriptionRendersReleaseNotes: the notes are rendered from
// Markdown; their raw HTML and script links are dropped, and every
// value is escaped.
func TestDescriptionRendersReleaseNotes(t *testing.T) {
	body := "| Package | Change |\n|---|---|\n| a<b | `1` → `2` |\n\n### Release Notes\n\n<details>\n<summary>a</summary>\n\n" +
		"### [`v2.0.0`](https://example.com/v2)\n\n- **Breaking**: [x](javascript:alert(1))\n\n</details>\n\n---\n"
	got := Description(PullRequest{Repository: "o/r", Number: 7, URL: "https://github.com/o/r/pull/7?a=1&b=2", Body: body},
		Updates(body)[0])
	want := `<p>Renovate proposes upgrading <code>a&lt;b</code> from <code>1</code> to <code>2</code> in ` +
		`<a href="https://github.com/o/r/pull/7?a=1&amp;b=2">o/r#7</a>.</p>` + "\n" +
		"<h2>Release notes</h2>\n" +
		"<!-- raw HTML omitted -->\n" +
		`<h3><a href="https://example.com/v2"><code>v2.0.0</code></a></h3>` + "\n" +
		"<ul>\n<li><strong>Breaking</strong>: <a href=\"\">x</a></li>\n</ul>\n" +
		"<!-- raw HTML omitted -->\n" +
		"<p><code>gordon:renovate-major=o/r:a&lt;b@2</code></p>"
	if got != want {
		t.Errorf("Description =\n%s\nwant\n%s", got, want)
	}
	if !HasMark(got, Mark("o/r", "a<b@2")) {
		t.Error("the description lacks its own mark")
	}
}

// TestDescriptionOfARealPullRequest: the real setup-opentofu body's notes
// are rendered under their heading, before the mark.
func TestDescriptionOfARealPullRequest(t *testing.T) {
	pr := loadPR(t, "pr486.json")
	got := Description(PullRequest{Repository: "sperano/hollingsworth", Number: pr.Number, URL: pr.HTMLURL, Body: pr.Body},
		Updates(pr.Body)[0])
	for _, want := range []string{
		`<a href="https://github.com/sperano/hollingsworth/pull/486">sperano/hollingsworth#486</a>`,
		"<h2>Release notes</h2>\n",
		`<h3><a href="https://redirect.github.com/opentofu/setup-opentofu/releases/tag/v2.0.2"><code>v2.0.2</code></a></h3>`,
		"<h4>What's Changed</h4>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	if strings.Contains(got, "Configuration") || strings.Contains(got, "rebase-check") {
		t.Error("description carries the body past the release notes")
	}
	if !strings.HasSuffix(got, "<p><code>gordon:renovate-major=sperano/hollingsworth:opentofu/setup-opentofu@2</code></p>") {
		t.Errorf("description ends %q", got[len(got)-120:])
	}
}

// TestDescriptionImagesBecomeLinks: a release-note image is rendered as
// a link to it, with its alt text or else its URL, never as an img.
func TestDescriptionImagesBecomeLinks(t *testing.T) {
	body := "### Release Notes\n\n![badge](https://e.x/p.png \"t\") and ![](https://e.x/q.png)\n\n### Configuration\n"
	got := Description(PullRequest{Repository: "o/r", Number: 1, URL: "https://u", Body: body},
		Update{Package: "p", From: "1", To: "2"})
	want := `<p><a href="https://e.x/p.png" title="t">badge</a> and <a href="https://e.x/q.png">https://e.x/q.png</a></p>`
	if !strings.Contains(got, want) || strings.Contains(got, "<img") {
		t.Fatalf("description %q, want %q and no img", got, want)
	}
}

// TestDescriptionImageInLinkBecomesText: an image inside a link (a badge)
// keeps the outer link and becomes its alt text or else its URL, so no
// link is nested in another and no img is left.
func TestDescriptionImageInLinkBecomesText(t *testing.T) {
	body := "### Release Notes\n\n[![badge](https://e.x/p.png)](https://h.x/a) [![](https://e.x/q.png)](https://h.x/b)\n\n### Configuration\n"
	got := Description(PullRequest{Repository: "o/r", Number: 1, URL: "https://u", Body: body},
		Update{Package: "p", From: "1", To: "2"})
	want := `<p><a href="https://h.x/a">badge</a> <a href="https://h.x/b">https://e.x/q.png</a></p>`
	if !strings.Contains(got, want) || strings.Contains(got, "<img") {
		t.Fatalf("description %q, want %q and no img", got, want)
	}
}

// TestDescriptionImageUnderEmphasisInLinkBecomesText: an image deeper in a
// link (Link > Emphasis > Image) also becomes text, not a nested link.
func TestDescriptionImageUnderEmphasisInLinkBecomesText(t *testing.T) {
	body := "### Release Notes\n\n[*![em](https://e.x/p.png)*](https://h.x/a)\n\n### Configuration\n"
	got := Description(PullRequest{Repository: "o/r", Number: 1, URL: "https://u", Body: body},
		Update{Package: "p", From: "1", To: "2"})
	want := `<p><a href="https://h.x/a"><em>em</em></a></p>`
	if !strings.Contains(got, want) || strings.Contains(got, "<img") {
		t.Fatalf("description %q, want %q and no img", got, want)
	}
}

// TestDescriptionLinkInImageAltBecomesText: a link or autolink in an
// image's alt text becomes its text, so the image's link holds no link.
func TestDescriptionLinkInImageAltBecomesText(t *testing.T) {
	body := "### Release Notes\n\n![a [b](https://c.x/) *[e](https://f.x/)* https://g.x/z](https://d.x/i.png)\n\n### Configuration\n"
	got := Description(PullRequest{Repository: "o/r", Number: 1, URL: "https://u", Body: body},
		Update{Package: "p", From: "1", To: "2"})
	want := `<p><a href="https://d.x/i.png">a b <em>e</em> https://g.x/z</a></p>`
	if !strings.Contains(got, want) || strings.Contains(got, "<img") {
		t.Fatalf("description %q, want %q and no img", got, want)
	}
}

// TestDescriptionAutolinkInAltOfImageInLinkBecomesText: an autolink in the
// alt text of an image inside a link becomes its text, so the outer link
// holds no link. (CommonMark forbids an inline link there: a link text
// cannot contain a link, so [![a [b](c)](d)](h) is no outer link at all.)
func TestDescriptionAutolinkInAltOfImageInLinkBecomesText(t *testing.T) {
	body := "### Release Notes\n\n[![a <https://c.x/>](https://d.x/i.png)](https://h.x/)\n\n### Configuration\n"
	got := Description(PullRequest{Repository: "o/r", Number: 1, URL: "https://u", Body: body},
		Update{Package: "p", From: "1", To: "2"})
	want := `<p><a href="https://h.x/">a https://c.x/</a></p>`
	if !strings.Contains(got, want) || strings.Contains(got, "<img") || strings.Contains(got, `href="https://c.x/"`) {
		t.Fatalf("description %q, want %q, no img and no link to https://c.x/", got, want)
	}
}
