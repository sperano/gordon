package renovate

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/util"
)

// titlePrefix starts every task title; SearchText finds a package's
// tasks by it.
const titlePrefix = "Major upgrade: "

// Title is the task's title: Major upgrade: <package> <from> → <to>.
func Title(u Update) string {
	return titlePrefix + u.Package + " " + u.From + " → " + u.To
}

// SearchText is the title text every task of a package carries, which a
// Vikunja task search matches.
func SearchText(pkg string) string { return titlePrefix + pkg + " " }

// markPrefix starts a mark: gordon:renovate-major=<repository>:<key>.
const markPrefix = "gordon:renovate-major="

// Mark is the plain-text mark of the task of an update's key on the
// repository.
func Mark(repository, key string) string {
	return markPrefix + repository + ":" + key
}

// HasMark reports a description carrying the mark (HTML-escaped, as
// Description writes it) as a whole: "pkg@2" is not "pkg@20".
func HasMark(description, mark string) bool {
	escaped := html.EscapeString(mark)
	for rest := description; ; {
		i := strings.Index(rest, escaped)
		if i < 0 {
			return false
		}
		rest = rest[i+len(escaped):]
		if rest == "" || !versionChar(rest[0]) {
			return true
		}
	}
}

// versionChar is a byte that may continue a package name or version.
func versionChar(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || strings.IndexByte("._-+", b) >= 0
}

// PullRequest is what a task's description says of the pull request.
type PullRequest struct {
	Repository string
	Number     int
	URL        string
	Body       string
}

// markdown renders release notes the way GitHub shows them (tables,
// autolinks, strikethrough), dropping their raw HTML and turning their
// images into links: the notes come from upstream changelogs, not from a
// trusted author.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(imagesAsLinks{}, imagesPriority))))

// imagesPriority places imagesAsLinks among the AST transformers, which
// all run after parsing; it needs no particular place.
const imagesPriority = 1000

// Description is the task's HTML description: the update and its pull
// request's link, the pull request's release notes rendered, and the
// task's mark as its last line.
func Description(pr PullRequest, u Update) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<p>Renovate proposes upgrading <code>%s</code> from <code>%s</code> to <code>%s</code> in <a href=\"%s\">%s#%d</a>.</p>\n",
		html.EscapeString(u.Package), html.EscapeString(u.From), html.EscapeString(u.To),
		html.EscapeString(pr.URL), html.EscapeString(pr.Repository), pr.Number)
	notes := ReleaseNotes(pr.Body)
	if notes == "" {
		b.WriteString("<p>The pull request lists no release notes.</p>\n")
	} else {
		var rendered bytes.Buffer
		// goldmark fails only when its writer does; a buffer never does.
		_ = markdown.Convert([]byte(notes), &rendered)
		b.WriteString("<h2>Release notes</h2>\n")
		b.Write(rendered.Bytes())
	}
	fmt.Fprintf(&b, "<p><code>%s</code></p>", html.EscapeString(Mark(pr.Repository, u.Key())))
	return b.String()
}
