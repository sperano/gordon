package notice

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// The PR readiness notice kinds (notice_kind.py).
const (
	Ready         = "ready"
	RoundLimit    = "round-limit"
	ChecksMissing = "checks-missing"
	MergeRefused  = "merge-refused"
	// MergeNowRefused reports the owner's merge (the merge command)
	// GitHub declined.
	MergeNowRefused = "merge-now-refused"
)

// shortSHALength is the head SHA prefix the readiness notices show.
const shortSHALength = 8

// ShortSHA is a head SHA's first shortSHALength characters.
func ShortSHA(sha string) string {
	if len(sha) < shortSHALength {
		return sha
	}
	return sha[:shortSHALength]
}

// Head names the pull-request head a readiness notice is about, with
// the notice's own payload: the limited reviews of a round-limit notice,
// the missing checks of a checks-missing one, GitHub's answer of a
// refused merge.
type Head struct {
	Repo   string
	Number int
	SHA    string
	Extra  string
}

// headDetail is the Detail of a readiness notice action:
// <owner>/<repo>#<number>@<sha>[ <extra>].
var headDetail = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([1-9][0-9]*)@([0-9a-f]+)(?: (.*))?$`)

// Detail is the head's action detail.
func (h Head) Detail() string {
	d := fmt.Sprintf("%s#%d@%s", h.Repo, h.Number, h.SHA)
	if h.Extra != "" {
		d += " " + h.Extra
	}
	return d
}

// ParseHead parses a readiness notice's detail.
func ParseHead(detail string) (Head, error) {
	m := headDetail.FindStringSubmatch(detail)
	if m == nil {
		return Head{}, fmt.Errorf("readiness notice detail %q", detail)
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return Head{}, fmt.Errorf("readiness notice detail %q: %w", detail, err)
	}
	return Head{Repo: m[1], Number: n, SHA: m[3], Extra: m[4]}, nil
}

// URL is the pull request's GitHub URL.
func (h Head) URL() string { return fmt.Sprintf("https://github.com/%s/pull/%d", h.Repo, h.Number) }

// opening is the shared start of the readiness notices.
func (h Head) opening(heading string) string {
	return fmt.Sprintf("%s: %s. HEAD %s. ", heading, mdLink(fmt.Sprintf("%s#%d", h.Repo, h.Number), h.URL()),
		code(ShortSHA(h.SHA)))
}

// The readiness notices' headings.
const (
	readyHeading           = "READY TO MERGE"
	roundLimitHeading      = "ROUND LIMIT REACHED"
	checksMissingHeading   = "CHECKS MISSING"
	mergeRefusedHeading    = "AUTO-MERGE REFUSED"
	mergeNowRefusedHeading = "MERGE REFUSED"
)

// ReadyText is reconcile_pr_ready.ready_comment.
func ReadyText(h Head) string {
	return h.opening(readyHeading) + "CHECKS AND AUTOMATED REVIEW FOLLOW-UPS ARE FINISHED."
}

// Limited is one review whose findings a round limit left unaddressed.
type Limited struct {
	Author string `json:"author"`
	Review int64  `json:"review"`
}

// LimitedExtra is a round-limit notice's payload.
func LimitedExtra(limited []Limited) string {
	b, _ := json.Marshal(limited) //nolint:errcheck // strings and integers always encode
	return string(b)
}

// RoundLimitText is review_findings.round_limit_comment for the reviews
// the head's payload lists.
func RoundLimitText(h Head) (string, error) {
	var limited []Limited
	if err := json.Unmarshal([]byte(h.Extra), &limited); err != nil || len(limited) == 0 {
		return "", fmt.Errorf("round-limit notice reviews %q", h.Extra)
	}
	links := make([]string, len(limited))
	for i, l := range limited {
		links[i] = mdLink(fmt.Sprintf("%s review %d", l.Author, l.Review),
			fmt.Sprintf("%s#pullrequestreview-%d", h.URL(), l.Review))
	}
	return h.opening(roundLimitHeading) + "CHECKS ARE FINISHED, BUT THE REVIEW ROUND LIMIT STOPPED THE AUTOMATED " +
		"FOLLOW-UPS WITH FINDINGS UNADDRESSED: " + strings.Join(links, ", ") + ". REVIEW THEM, OR ASK FOR A " +
		"FOLLOW-UP ON THE PULL REQUEST, BEFORE MERGING.", nil
}

// MissingExtra is a checks-missing notice's payload: the missing names.
func MissingExtra(names []string) string {
	b, _ := json.Marshal(names) //nolint:errcheck // strings always encode
	return string(b)
}

// ChecksMissingText is missing_checks.notice for the checks the head's
// payload names, absent after minutes.
func ChecksMissingText(h Head, minutes int) (string, error) {
	var names []string
	if err := json.Unmarshal([]byte(h.Extra), &names); err != nil || len(names) == 0 {
		return "", fmt.Errorf("checks-missing notice checks %q", h.Extra)
	}
	return h.opening(checksMissingHeading) + fmt.Sprintf("EXPECTED CI CHECKS STILL ABSENT AFTER %d MINUTES: %s. ",
		minutes, codes(names)) + "THE READY-TO-MERGE NOTICE WAITS FOR THEM. IS THE GITHUB ACTIONS " +
		"WORKFLOW DISABLED, OUT OF MINUTES OR NOT TRIGGERED? IF A CHECK IS GONE FOR GOOD, DROP IT FROM " +
		code("prReadiness.ciChecks") + ".", nil
}

// MergeRefusedText is auto_merge.refused_comment for GitHub's answer,
// the head's payload.
func MergeRefusedText(h Head) string {
	return h.opening(mergeRefusedHeading) + "GITHUB SAID: " + code(h.Extra) +
		". EVERY SCAN TRIES AGAIN; MERGE IT BY HAND OR REMOVE THE LABEL."
}

// MergeNowRefusedText reports the owner's merge GitHub declined, its
// answer the head's payload: no scan tries it again.
func MergeNowRefusedText(h Head) string {
	return h.opening(mergeNowRefusedHeading) + "GITHUB SAID: " + code(h.Extra) +
		". MERGE IT BY HAND, OR SEND THE MERGE AGAIN ONCE GITHUB WOULD TAKE IT."
}

// headings maps each readiness kind to its heading.
var headings = map[string]string{
	Ready: readyHeading, RoundLimit: roundLimitHeading, ChecksMissing: checksMissingHeading,
	MergeRefused: mergeRefusedHeading, MergeNowRefused: mergeNowRefusedHeading,
}

// HeadPosted reports whether comments, the thread of target, hold the
// kind's readiness notice Gordon recorded about the head h: the same
// pull request and head, whatever payload each carries, so one head is
// noticed once.
func HeadPosted(comments []event.TaskComment, target action.Target, kind string, h Head) bool {
	if _, ok := headings[kind]; !ok {
		return false
	}
	return slices.ContainsFunc(comments, func(c event.TaskComment) bool {
		d, ok := RecordedDetail(c, target, kind)
		got, err := ParseHead(d)
		return ok && err == nil && got.Repo == h.Repo && got.Number == h.Number && got.SHA == h.SHA
	})
}
