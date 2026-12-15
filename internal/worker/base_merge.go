package worker

import (
	"context"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// Comparison is GitHub's comparison of a head with a base: the head's
// status relative to the base ("identical", "ahead", "behind",
// "diverged") and the files changed since their merge base. Truncated
// is a listing that may have left files out.
type Comparison struct {
	Status    string
	Files     []ChangedFile
	Truncated bool
}

// ChangedFile is a file of a comparison: its path, its change, its blob
// on the head side, its patch (empty for a binary or too large diff) and,
// for a rename, the path it was renamed from.
type ChangedFile struct {
	Filename         string `json:"filename"`
	Status           string `json:"status"`
	SHA              string `json:"sha"`
	Patch            string `json:"patch"`
	PreviousFilename string `json:"previous_filename"`
}

// The comparison statuses of a commit on the base branch: the base is
// that commit or has it.
const (
	compareIdentical = "identical"
	compareAhead     = "ahead"
)

// baseOnlyMerge reports whether head, a merge commit of base into from
// (its parents, in that order), brings in only the base branch: base is
// on the pull request's base branch, and head changes, against base, the
// files from changed against its merge base and no other, each either
// as from has it or, for a file the base changed too, with from's very
// hunks. Anything it cannot tell (a truncated listing, a missing patch)
// is not base-only, so the push is reviewed.
func (s StateReader) baseOnlyMerge(ctx context.Context, pr event.PullRequest, from, base, head string) (bool, error) {
	r := s.BaseUpdates
	onBase, err := r.Compare(ctx, pr.Repository, base, pr.BaseRef)
	if err != nil || (onBase.Status != compareIdentical && onBase.Status != compareAhead) {
		return false, err
	}
	var cmps [3]Comparison
	for i, bh := range [3][2]string{{base, from}, {base, head}, {from, base}} {
		if cmps[i], err = r.Compare(ctx, pr.Repository, bh[0], bh[1]); err != nil || cmps[i].Truncated {
			return false, err
		}
	}
	return sameChanges(cmps[0].Files, cmps[1].Files, cmps[2].Files), nil
}

// sameChanges reports whether now (the merge against the base) changes
// the files own (the reviewed head against its merge base) changes, each
// the same way: the same status and rename source, and the same blob or,
// for a file the base changed too (inBase), the same hunks wherever they
// now start.
func sameChanges(own, now, inBase []ChangedFile) bool {
	if len(own) != len(now) {
		return false
	}
	for _, n := range now {
		i := slices.IndexFunc(own, func(o ChangedFile) bool { return o.Filename == n.Filename })
		if i < 0 || own[i].Status != n.Status || own[i].PreviousFilename != n.PreviousFilename {
			return false
		}
		if own[i].SHA == n.SHA {
			continue
		}
		changed := slices.ContainsFunc(inBase, func(b ChangedFile) bool { return b.Filename == n.Filename })
		if !changed || n.Patch == "" || hunks(n.Patch) != hunks(own[i].Patch) {
			return false
		}
	}
	return true
}

// hunks is a patch without its hunk headers, which name where each hunk
// starts: the base's changes elsewhere in the file move them.
func hunks(patch string) string {
	lines := strings.Split(patch, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "@@") }), "\n")
}
