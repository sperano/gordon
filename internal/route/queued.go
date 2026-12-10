package route

import (
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
)

// holdSeqSep separates a hold notice's key from its place among the
// run's hold notices: a hold key's fields never contain it, and a hold
// key has a fixed number of fields, so no seq makes it another's.
const holdSeqSep = ":"

// HoldActions are the writes of a run held back from Kelos on its Vikunja
// task, queued on the run's generation: the notice of the hold, recorded
// on the task's thread (the owner's request it holds gets no ⏳ on
// Vikunja any more: the notice says it). seq is the notice's place among
// the run's hold notices (0 for the first): a deferral for the reason of
// the newest one passes that one's seq, so it queues no other; a changed
// reason, even back to an earlier one, passes the next and posts a new
// notice. A held submission leaves the task running: no label says it
// waits.
func HoldActions(task int64, h notice.Hold, seq int) []action.Action {
	note := action.Notice(action.VikunjaTask(task), notice.Queued, h.Key())
	note.Detail = h.Detail()
	if seq > 0 {
		note.Key += holdSeqSep + strconv.Itoa(seq)
	}
	return []action.Action{note}
}
