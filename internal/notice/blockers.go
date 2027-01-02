package notice

import (
	"fmt"

	"github.com/sperano/gordon/internal/event"
)

// blockerDoneMark opens the blocker-done notice.
const blockerDoneMark = "THE COAST IS CLEAR"

// BlockerDoneText is the notice that blocker, the last open task blocking
// this one, is done while this one waits for no start (it waits on the
// owner or sits in the backlog): Gordon starts nothing, the owner does.
func (c Chain) BlockerDoneText(blocker event.Task) string {
	return fmt.Sprintf("%s: %s IS DONE, AND NOTHING BLOCKS THIS TASK NOW. NOBODY SET IT TO START WHEN "+
		"UNBLOCKED, SO IT WAITS FOR YOU: START IT WHEN YOU'RE READY.", blockerDoneMark, c.TaskLink(blocker))
}
