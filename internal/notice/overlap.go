package notice

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// Kinds of the sibling pull request notices (no legacy marker kinds).
const (
	// PROverlap is the parent's notice that two of its subtasks' open
	// pull requests change the same files, once per pair.
	PROverlap = "pr-overlap"
	// MergeHeld is a task's notice that Gordon's merge when green of its
	// head waits for an earlier sibling's overlapping pull request.
	MergeHeld = "merge-held"
)

// Pair is the detail of a pr-overlap notice: the subtask whose pull
// request merges first, then the other.
type Pair struct{ Earlier, Later int64 }

// Detail is the pair as a notice detail: "<earlier>-<later>".
func (p Pair) Detail() string { return fmt.Sprintf("%d-%d", p.Earlier, p.Later) }

// Held is the detail of a merge-held notice: the held head's short SHA
// and the earlier subtask it waits for, so one head says it once.
type Held struct {
	SHA     string
	Earlier int64
}

// Detail is the hold as a notice detail: "<short sha>-<earlier>".
func (h Held) Detail() string { return fmt.Sprintf("%s-%d", ShortSHA(h.SHA), h.Earlier) }

// ParsePair reads a pr-overlap detail.
func ParsePair(detail string) (Pair, error) {
	a, b, err := twoIDs(detail)
	return Pair{Earlier: a, Later: b}, err
}

// ParseHeld reads a merge-held detail.
func ParseHeld(detail string) (Held, error) {
	sha, id, ok := strings.Cut(detail, "-")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || sha == "" || err != nil || n <= 0 {
		return Held{}, fmt.Errorf("merge-held detail %q: want <sha>-<task id>", detail)
	}
	return Held{SHA: sha, Earlier: n}, nil
}

func twoIDs(detail string) (int64, int64, error) {
	x, y, ok := strings.Cut(detail, "-")
	a, errA := strconv.ParseInt(x, 10, 64)
	b, errB := strconv.ParseInt(y, 10, 64)
	if !ok || errA != nil || errB != nil || a <= 0 || b <= 0 {
		return 0, 0, fmt.Errorf("pr-overlap detail %q: want <task id>-<task id>", detail)
	}
	return a, b, nil
}

// OverlapText is the parent's notice that the open pull requests of
// earlier and later change the same files.
func (c Chain) OverlapText(earlier, later event.Task) string {
	return fmt.Sprintf("SIBLING PULL REQUESTS OVERLAP: %s AND %s CHANGE THE SAME FILES. MERGE WHEN GREEN MERGES "+
		"%s FIRST AND HOLDS %s UNTIL IT IS MERGED OR CLOSED, UNLESS A TRIAL MERGE OF THEIR HEADS IS CLEAN. ONCE "+
		"ONE IS MERGED, I UPDATE THE OTHER'S BRANCH SO ITS CHECKS RUN AGAIN. A MERGE BY HAND IS NEVER HELD.",
		c.TaskLink(earlier), c.TaskLink(later), c.TaskLink(earlier), c.TaskLink(later))
}

// HeldText is a task's notice that Gordon's merge when green of head
// waits for earlier's overlapping pull request, their trial merge not
// clean.
func (c Chain) HeldText(head string, earlier event.Task) string {
	return fmt.Sprintf("MERGE WHEN GREEN WAITS: %s IS READY, BUT %s COMES FIRST, ITS OPEN PULL REQUEST "+
		"CHANGES THE SAME FILES AND A TRIAL MERGE OF THE TWO IS NOT CLEAN. I MERGE THIS ONE ONCE THAT ONE IS "+
		"MERGED OR CLOSED. MERGE IT BY HAND TO GO FIRST.", code(ShortSHA(head)), c.TaskLink(earlier))
}
