// Package notice holds Gordon's notices: their texts (Markdown), and the
// readers that recognise a notice Gordon posted.
//
// A notice is recognised only by Gordon's own record of it: the entry it
// recorded on the task's thread (event.TaskComment.Notice), keyed by the
// action that posted it (action.Notice). Neither a message's text nor
// its author makes it one of Gordon's notices.
package notice

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// Kinds of the notices Gordon posts: an action's value, the kind its key
// names (action.Notice).
const (
	Start        = "start"
	Stop         = "stop"
	Failed       = "failed"
	ChainStarted = "chain-started"
	ChainWaiting = "chain-waiting"
	ChainStopped = "chain-stopped"
	ChainNoAgent = "chain-no-agent"
	ChainDone    = "chain-done"
	// ChainCycle is a chain's subtasks on a blocked-by cycle, which none
	// of them can start until the owner breaks it.
	ChainCycle = "chain-cycle"
	PROpen     = "pr-open"
	Merged     = "merged"
	// CancelStop renders a cancel command's stop notice.
	CancelStop = "cancel-stop"
	// PRRunsStop renders a cancel command's stop notice when it stopped
	// only the pull-request runs its task leads.
	PRRunsStop = "pr-runs-stop"
)

// BlockerDone is the notice kind of the last open blocker of a task that
// waits for no start getting done: nothing starts the task, the owner
// does.
const BlockerDone = "blocker-done"

// Recorded are the notices Gordon recorded among comments, oldest first.
func Recorded(comments []event.TaskComment) []event.TaskComment {
	var out []event.TaskComment
	for _, c := range comments {
		if c.Notice {
			out = append(out, c)
		}
	}
	return out
}

// RecordedDetail is the detail of c when c is a notice of kind Gordon
// recorded on target, read from its key (action.Notice's); false for any
// other message.
func RecordedDetail(c event.TaskComment, target action.Target, kind string) (string, bool) {
	if !c.Notice {
		return "", false
	}
	prefix := action.Notice(target, kind, "").Key
	if c.Key == prefix {
		return "", true
	}
	if d, ok := strings.CutPrefix(c.Key, prefix+":"); ok {
		return d, true
	}
	return "", false
}

// Posted reports whether comments hold a notice Gordon recorded under
// key.
func Posted(comments []event.TaskComment, key string) bool {
	return key != "" && slices.ContainsFunc(comments, func(c event.TaskComment) bool {
		return c.Notice && c.Key == key
	})
}

// ChainStartedFor reports whether the parent's thread (comments, parent
// its target) records the notice that its chain started the subtask:
// the chain then never moves it again.
func ChainStartedFor(comments []event.TaskComment, parent action.Target, subtask int64) bool {
	return Posted(comments, action.Notice(parent, ChainStarted, strconv.FormatInt(subtask, 10)).Key)
}
