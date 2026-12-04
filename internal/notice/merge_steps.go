package notice

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// MergeSteps is the notice that reposts, once a PR is merged, the
// task's latest comment listing what to do after the merge.
const MergeSteps = "merge-steps"

const mergeStepsMarker = "<!-- gordon:merge-steps comment="

// mergeStepsHeading is how such a comment opens: a heading line ending
// with a colon ("Once the PR is merged, run:", "After merge:") or the
// merge phrase alone ("Post-merge"). A sentence that only starts with
// the phrase ("After merging I will watch the deploy") is prose.
var mergeStepsHeading = regexp.MustCompile(`(?i)^\W*(?:(?:once|after|when)\s+(?:the\s+|this\s+)?(?:pr|pull\s+request)\s+(?:is\s+|gets\s+|has\s+been\s+)?merged|after[\s-]+merg(?:e|ing)|post-merge)\b(?:[^:]*:)?\W*$`)

// blockTag starts or ends a line of a comment's HTML; anyComment is
// an HTML comment, an unterminated one running to the end.
var (
	blockTag   = regexp.MustCompile(`(?i)</?(?:p|br|pre|div|h[1-6]|li|ul|ol|blockquote|table|tr)\b[^>]*>`)
	anyComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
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

// MergeStepsMarker marks Gordon's repost of the steps comment.
func MergeStepsMarker(comment int64) string {
	return fmt.Sprintf("%s%d -->", mergeStepsMarker, comment)
}

// MergeStepsReposted reports whether a trusted comment already reposts
// the steps comment (at an earlier PR's merge, say).
func MergeStepsReposted(trusted []event.TaskComment, comment int64) bool {
	m := MergeStepsMarker(comment)
	for _, c := range trusted {
		if strings.Contains(c.Body, m) {
			return true
		}
	}
	return false
}

// stripComments drops every HTML comment until none is left: one pass
// over "<!<!-- x -->-- m -->" would leave "<!-- m -->" behind. Each
// pass that changes the text shortens it, so the loop ends.
func stripComments(body string) string {
	for {
		out := anyComment.ReplaceAllString(body, "")
		if out == body {
			return out
		}
		body = out
	}
}

// MergeStepsText reposts the steps comment for the merged PR url,
// linking the original at commentURL. The original's HTML comments are
// dropped: posted by Gordon's user, a marker in them would be trusted.
func MergeStepsText(url, commentURL string, c event.TaskComment) string {
	body := stripComments(c.Body)
	return fmt.Sprintf(`<p>MERGED <a href="%s">%s</a>. <a href="%s">THESE STEPS</a> ARE YOURS TO RUN NOW:</p>`,
		escape(url), escape(prLabel(url)), escape(commentURL)) + body + MergeStepsMarker(c.ID)
}
