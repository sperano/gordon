package notice

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

const (
	prCreatedCloser = "THE AGENT'S LOCAL CHECKS PASSED; GITHUB CHECKS AND AUTOMATED REVIEWS MAY STILL BE RUNNING."
	prReadyPromise  = " I'LL SPEAK UP AGAIN WHEN IT'S READY TO MERGE."
	mergedCloser    = "WHAT A BEAUTY. CASE CLOSED."
)

// PRURL is the GitHub URL of a pull request named owner/repo#number (a
// pr-open or merged notice's detail).
func PRURL(ref string) (string, error) {
	repo, num, ok := strings.Cut(ref, "#")
	n, err := strconv.Atoi(num)
	owner, name, _ := strings.Cut(repo, "/")
	if !ok || err != nil || n <= 0 || strings.Count(repo, "/") != 1 || owner == "" || name == "" {
		return "", fmt.Errorf("pull request reference %q", ref)
	}
	return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n), nil
}

func prLabel(url string) string {
	return strings.Replace(strings.TrimPrefix(url, "https://github.com/"), "/pull/", "#", 1)
}

// PROpenText is pr_open.created_comment: the PR's provisional
// announcement, promising a ready notice when readiness is enabled.
func PROpenText(url string, readiness bool) string {
	text := fmt.Sprintf("PR CREATED: %s. %s", mdLink(prLabel(url), url), prCreatedCloser)
	if readiness {
		text += prReadyPromise
	}
	return text
}

// MergedText is merge_close.merged_comment.
func MergedText(url string) string {
	return fmt.Sprintf("MERGED: %s. %s", mdLink(url, url), mergedCloser)
}

// PROpenPosted reports whether comments, the thread of target, hold the
// pr-open notice Gordon recorded about the pull request at url.
func PROpenPosted(comments []event.TaskComment, target action.Target, url string) bool {
	return slices.ContainsFunc(comments, func(c event.TaskComment) bool {
		ref, ok := RecordedDetail(c, target, PROpen)
		u, err := PRURL(ref)
		return ok && err == nil && u == url
	})
}
