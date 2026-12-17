package notice

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"slices"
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

// htmlTag is any HTML tag, dropped from a message's text.
var htmlTag = regexp.MustCompile(`(?s)<[^>]*>`)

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

// LatestMergeSteps is the newest message, not a notice Gordon recorded,
// that lists after-merge steps: a later list replaces an earlier one.
func LatestMergeSteps(comments []event.TaskComment) (event.TaskComment, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if !c.Notice && IsMergeSteps(c.Body) {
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

// MergeStepsReposted reports whether a notice Gordon recorded among
// comments already reposts the steps message c (at an earlier PR's
// merge, say): its Markdown carries c's marker.
func MergeStepsReposted(comments []event.TaskComment, c event.TaskComment) bool {
	m := MergeStepsMarker(c)
	return slices.ContainsFunc(comments, func(r event.TaskComment) bool {
		return r.Notice && strings.Contains(r.Markdown, m)
	})
}

// stripComments drops every HTML comment, in one pass over body. The
// text kept so far is scanned as it grows, so a comment that only forms
// once an inner one is gone ("<!<!-- x -->-- m -->") is dropped too: a
// close drops the text from the latest open still pending, and an open
// left pending at the end drops the rest, as HTML hides it. No "<!--"
// survives.
func stripComments(body string) string {
	out, opens := dropClosedComments(body)
	if len(opens) > 0 {
		out = out[:opens[0]]
	}
	return string(out)
}

// stripTextComments drops every complete comment from text that is not
// HTML, but only the "<!--" of an open left pending, keeping the text
// after it: nothing hides that text, so it is part of the steps. Until
// no "<!--" survives, as dropping an open can form another.
func stripTextComments(text string) string {
	for {
		out, opens := dropClosedComments(text)
		for _, o := range slices.Backward(opens) {
			out = slices.Delete(out, o, o+len(commentOpen))
		}
		if string(out) == text {
			return text
		}
		text = string(out)
	}
}

// dropClosedComments is body with every closed comment dropped, as
// stripComments scans it, and where each open still pending at the end
// starts in it, in order.
func dropClosedComments(body string) ([]byte, []int) {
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
	return out, opens
}

// MergeStepsText reposts the steps message for the merged PR url,
// linking the original at commentURL (unlinked when ""), then the
// marker naming it. The original's HTML comments are dropped: recorded
// in Gordon's notice, a marker in them would read as its own.
func MergeStepsText(url, commentURL string, c event.TaskComment) string {
	steps := theseSteps
	if commentURL != "" {
		steps = mdLink(theseSteps, commentURL)
	}
	return paragraphs(fmt.Sprintf("MERGED %s. %s ARE YOURS TO RUN NOW:", mdLink(prLabel(url), url), steps),
		repostedSteps(c), MergeStepsMarker(c))
}

// repostedSteps is the steps message c as the repost quotes it: a
// message Gordon recorded as its Markdown, a Vikunja comment's HTML as
// its text, line by line, in a fenced block.
func repostedSteps(c event.TaskComment) string {
	if c.Markdown != "" {
		return strings.TrimSpace(stripComments(c.Markdown))
	}
	// textLines unescapes entities, so an escaped marker in a Vikunja
	// comment forms a comment there: strip again before quoting it,
	// keeping the text after an escaped open never closed.
	return fenced(stripTextComments(textLines(stripComments(c.Body))))
}

// textLines is an HTML body's text: a line per block, blank lines
// dropped.
func textLines(body string) string {
	text := html.UnescapeString(htmlTag.ReplaceAllString(blockTag.ReplaceAllString(body, "\n"), ""))
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if l := strings.TrimRight(line, " \t\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// minFence is the shortest Markdown code fence.
const minFence = 3

// fenced is text in a Markdown code block whose fence is longer than any
// backtick run in it.
func fenced(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(minFence, longest+1))
	return fence + "\n" + text + "\n" + fence
}

// theseSteps is the repost's words for the steps it carries.
const theseSteps = "THESE STEPS"
