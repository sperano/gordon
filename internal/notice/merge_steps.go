package notice

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// MergeSteps is the notice that reposts, once a PR is merged, the
// task's latest comment listing what to do after the merge.
const MergeSteps = "merge-steps"

// The repost's markers of the steps message it reposts: a Vikunja
// comment's, or the entry's of a message Gordon recorded.
const (
	mergeStepsMarker      = "<!-- gordon:merge-steps comment="
	mergeStepsEntryMarker = "<!-- gordon:merge-steps entry="
)

// mergeStepsHeading is how such a comment opens: a heading line ending
// with a colon ("Once the PR is merged, run:", "After merge:") or the
// merge phrase alone ("Post-merge"). A sentence that only starts with
// the phrase ("After merging I will watch the deploy") is prose.
var mergeStepsHeading = regexp.MustCompile(`(?i)^\W*(?:(?:once|after|when)\s+(?:the\s+|this\s+)?(?:pr|pull\s+request)\s+(?:is\s+|gets\s+|has\s+been\s+)?merged|after[\s-]+merg(?:e|ing)|post-merge)\b(?:[^:]*:)?\W*$`)

// blockTag starts or ends a line of a comment's HTML.
var blockTag = regexp.MustCompile(`(?i)</?(?:p|br|pre|div|h[1-6]|li|ul|ol|blockquote|table|tr)\b[^>]*>`)

// commentOpen and commentClose delimit an HTML comment.
const (
	commentOpen  = "<!--"
	commentClose = "-->"
)

// firstLine is the first non-blank line of a comment's text.
func firstLine(body string) string {
	text := html.UnescapeString(htmlTag.ReplaceAllString(blockTag.ReplaceAllString(body, "\n"), ""))
	for line := range strings.SplitSeq(text, "\n") {
		if l := strings.TrimSpace(line); l != "" {
			return l
		}
	}
	return ""
}

// IsMergeSteps reports whether a comment opens with an after-merge
// heading.
func IsMergeSteps(body string) bool { return mergeStepsHeading.MatchString(firstLine(body)) }

// LatestMergeSteps is the newest comment, not by Gordon's own user,
// that lists after-merge steps: a later list replaces an earlier one.
func LatestMergeSteps(comments []event.TaskComment, service string) (event.TaskComment, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.Author != service && IsMergeSteps(c.Body) {
			return c, true
		}
	}
	return event.TaskComment{}, false
}

// MergeStepsMarker marks Gordon's repost of the steps message c: by its
// Vikunja comment, or by its entry when Gordon recorded it.
func MergeStepsMarker(c event.TaskComment) string {
	if c.ID == 0 {
		return fmt.Sprintf("%s%d -->", mergeStepsEntryMarker, c.Entry)
	}
	return fmt.Sprintf("%s%d -->", mergeStepsMarker, c.ID)
}

// MergeStepsReposted reports whether a trusted comment already reposts
// the steps message c (at an earlier PR's merge, say).
func MergeStepsReposted(trusted []event.TaskComment, c event.TaskComment) bool {
	m := MergeStepsMarker(c)
	for _, c := range trusted {
		if strings.Contains(c.Body, m) {
			return true
		}
	}
	return false
}

// stripComments drops every HTML comment, in one pass over body. The
// text kept so far is scanned as it grows, so a comment that only forms
// once an inner one is gone ("<!<!-- x -->-- m -->") is dropped too: a
// close drops the text from the latest open still pending, and an open
// left pending at the end drops the rest. No "<!--" survives.
func stripComments(body string) string {
	out := make([]byte, 0, len(body))
	var opens []int // where each pending comment starts in out
	for i := 0; i < len(body); i++ {
		out = append(out, body[i])
		switch n := len(out); {
		case bytes.HasSuffix(out, []byte(commentOpen)):
			opens = append(opens, n-len(commentOpen))
		case len(opens) > 0 && bytes.HasSuffix(out, []byte(commentClose)) &&
			n-len(commentClose) >= opens[len(opens)-1]+len(commentOpen):
			out = out[:opens[len(opens)-1]]
			opens = opens[:len(opens)-1]
		}
	}
	if len(opens) > 0 {
		out = out[:opens[0]]
	}
	return string(out)
}

// MergeStepsText reposts the steps message for the merged PR url,
// linking the original at commentURL (unlinked when ""). The original's
// HTML comments are dropped: posted by Gordon's user, a marker in them
// would be trusted.
func MergeStepsText(url, commentURL string, c event.TaskComment) string {
	steps := theseSteps
	if commentURL != "" {
		steps = fmt.Sprintf(`<a href="%s">%s</a>`, escape(commentURL), theseSteps)
	}
	body := stripComments(c.Body)
	return fmt.Sprintf(`<p>MERGED <a href="%s">%s</a>. %s ARE YOURS TO RUN NOW:</p>`,
		escape(url), escape(prLabel(url)), steps) + body + MergeStepsMarker(c)
}

// theseSteps is the repost's words for the steps it carries.
const theseSteps = "THESE STEPS"
