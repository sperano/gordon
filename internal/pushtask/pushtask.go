// Package pushtask renders the Vikunja task a push-trigger rule creates
// and reads back the mark it leaves in the task's description: the rule
// and the commit the task was created for. The mark is plain text, so it
// survives an edit of the description in Vikunja's editor; it counts only
// on a task Gordon's own Vikunja user created.
package pushtask

import (
	"html"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/profile"
)

// ShortSHALength is the length of the {short_sha} placeholder's commit.
const ShortSHALength = 7

// markPrefix starts a mark: gordon:push-task=<rule>@<sha>.
const markPrefix = "gordon:push-task="

// markPattern finds a mark: a rule name and a full commit id.
var markPattern = regexp.MustCompile(regexp.QuoteMeta(markPrefix) + `([a-z0-9-]+)@([0-9a-f]{40}(?:[0-9a-f]{24})?)\b`)

// Mark is the rule and commit a task was created for.
type Mark struct {
	Rule string
	SHA  string
}

// MarkText is a task's mark.
func MarkText(rule, sha string) string { return markPrefix + rule + "@" + sha }

// Parse returns the first mark of a description.
func Parse(description string) (Mark, bool) {
	m := markPattern.FindStringSubmatch(description)
	if m == nil {
		return Mark{}, false
	}
	return Mark{Rule: m[1], SHA: m[2]}, true
}

// Short is a commit's {short_sha}.
func Short(sha string) string {
	if len(sha) <= ShortSHALength {
		return sha
	}
	return sha[:ShortSHALength]
}

// Title is the rule's title for the commit.
func Title(rule profile.PushTask, sha string) string {
	return fill(rule.Title, rule, sha, false)
}

// Description is the rule's description for the commit, followed by a
// line naming the push and the task's mark.
func Description(rule profile.PushTask, sha string) string {
	source := "<p>Created by Gordon for a push to <code>" + html.EscapeString(rule.Repository) +
		"</code> <code>" + html.EscapeString(rule.Branch) + "</code> at <code>" + sha + "</code>.</p>\n" +
		"<p><code>" + MarkText(rule.Name, sha) + "</code></p>"
	body := strings.TrimSpace(fill(rule.Description, rule, sha, true))
	if body == "" {
		return source
	}
	return body + "\n" + source
}

// fill replaces the placeholders; escaped HTML-escapes the repository and
// branch for a description.
func fill(text string, rule profile.PushTask, sha string, escaped bool) string {
	repo, branch := rule.Repository, rule.Branch
	if escaped {
		repo, branch = html.EscapeString(repo), html.EscapeString(branch)
	}
	return strings.NewReplacer(profile.PlaceholderShortSHA, Short(sha), profile.PlaceholderSHA, sha,
		profile.PlaceholderRepository, repo, profile.PlaceholderBranch, branch).Replace(text)
}
