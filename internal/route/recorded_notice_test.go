package route_test

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// recordedNotice is the notice of kind and detail Gordon recorded on
// target's thread, its text md, as transcript.Comments reads it.
func recordedNotice(entry int64, target action.Target, kind, detail, md string) event.TaskComment {
	return event.TaskComment{Entry: entry, Author: "gordon", Body: notice.Markdown(md), Markdown: md,
		Key: action.Notice(target, kind, detail).Key, Notice: true}
}

// readyHeadNotice is the readiness notice of kind about the head sha
// Gordon recorded on the task's thread.
func readyHeadNotice(entry int64, kind, sha, md string) event.TaskComment {
	return recordedNotice(entry, readyTask, kind, notice.Head{Repo: repo, Number: 4, SHA: sha}.Detail(), md)
}
