package vikunjaimport

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/upstream"
)

// attachmentRelists bounds the extra listings of a task's attachments
// the import reads when one disagrees with Vikunja's count, or when no
// count is available: Vikunja orders the pages by nothing, so a listing
// can miss an attachment without any duplicate showing.
const attachmentRelists = 3

// listAttachments lists task id's attachments, checked: against Vikunja's
// count when it gives one (listing again, merged, until the count is
// met), or else listing again until two listings name the same ids. It
// returns them and a doubt ("" for none) for the report.
func (r *taskRun) listAttachments(ctx context.Context, id int64) ([]upstream.Attachment, string, error) {
	list := func() (atts []upstream.Attachment, err error) {
		err = r.im.Retry.do(ctx, func() (err error) { atts, err = r.im.Vikunja.Attachments(ctx, id); return err })
		return atts, err
	}
	atts, err := list()
	if err != nil {
		return nil, "", err
	}
	var count int
	var counted bool
	err = r.im.Retry.do(ctx, func() (err error) { count, counted, err = r.im.Vikunja.AttachmentCount(ctx, id); return err })
	if err != nil {
		return nil, "", err
	}
	merged := byID(atts)
	stable := false
	for range attachmentRelists {
		if counted && len(merged) == count {
			break
		}
		again, err := list()
		if err != nil {
			return nil, "", err
		}
		if !counted && slices.Equal(ids(again), ids(slices.Collect(maps.Values(merged)))) {
			stable = true
			break
		}
		maps.Copy(merged, byID(again))
	}
	out := slices.SortedFunc(maps.Values(merged), func(a, b upstream.Attachment) int { return cmp.Compare(a.ID, b.ID) })
	switch {
	case counted && len(out) != count:
		return out, fmt.Sprintf("task %d: attachments: %d listed, Vikunja counts %d", id, len(out), count), nil
	case !counted && !stable:
		return out, fmt.Sprintf("task %d: attachments: no count, and %d listings never agreed", id,
			attachmentRelists+1), nil
	}
	return out, "", nil
}

func byID(atts []upstream.Attachment) map[int64]upstream.Attachment {
	out := make(map[int64]upstream.Attachment, len(atts))
	for _, a := range atts {
		out[a.ID] = a
	}
	return out
}

// ids are atts' ids, sorted.
func ids(atts []upstream.Attachment) []int64 {
	out := make([]int64, len(atts))
	for i, a := range atts {
		out[i] = a.ID
	}
	slices.Sort(out)
	return out
}
