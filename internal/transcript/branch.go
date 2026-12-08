package transcript

import (
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// A task branched from a message leaves two entries in its parent's
// thread: the create-task command once decided (a command entry keyed by
// the command, its ref naming the message's entry), then the subtask
// once created (a subtask_event of detail DetailBranched keyed by the
// command and BranchCreatedSuffix, its ref naming the new task).
const (
	// EntryRefPrefix starts the ref of a branch's command entry: the id
	// of the transcript entry it is branched from follows.
	EntryRefPrefix = "entry/"
	// TaskRefPrefix starts the ref of a created branch's entry: the new
	// task's Gordon id follows.
	TaskRefPrefix = "task/"
	// DetailBranched is the detail of a created branch's entry.
	DetailBranched = "branched"
	// BranchCreatedSuffix ends the key of a created branch's entry, after
	// the command's request key.
	BranchCreatedSuffix = "/created"
)

// EntryRef is the ref of the command entry of a task branched from
// transcript entry id.
func EntryRef(id int64) string { return EntryRefPrefix + strconv.FormatInt(id, 10) }

// branch is what a create-task adds to a thread: nothing, unless its
// task is branched from a message. Then its parent's thread gets the
// command (detail "create-task", ref the message's entry, body the new
// task's title) whatever its outcome, and the notice of one that did
// nothing (refusal). The parent is a Gordon task (the mutation storing
// the command found it), whatever its project.
func branch(cfg profile.Config, ev event.Event, dec route.Decision) store.Transcript {
	nt := ev.Command.NewTask
	if nt == nil || nt.BranchParent() == 0 {
		return store.Transcript{}
	}
	parent := nt.BranchParent()
	entries := []store.TranscriptEntry{{TaskID: parent, Source: store.SourceGordon, Kind: store.KindCommand,
		Key: ev.RequestKey, Detail: string(ev.Command.Name), Ref: EntryRef(nt.BranchedFrom), Body: nt.Title}}
	if n, ok := refusal(cfg, ev, parent, dec); ok {
		entries = append(entries, n)
	}
	return store.Transcript{Entries: entries}
}

// CreatedBranch is the entry a created branch adds to its parent's
// thread: the Vikunja task parent got the Gordon task id, titled title,
// from the create-task whose request key is command.
func CreatedBranch(parent int64, command string, id int64, title string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: parent, Source: store.SourceGordon, Kind: store.KindSubtaskEvent,
		Key: command + BranchCreatedSuffix, Detail: DetailBranched, Ref: TaskRefPrefix + strconv.FormatInt(id, 10),
		Body: strings.TrimSpace(title)}
}
