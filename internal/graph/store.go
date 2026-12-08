package graph

import (
	"context"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// Store is what the resolvers read (internal/store's web reads) and the
// web app's commands they store.
type Store interface {
	TaskView(ctx context.Context, id int64) (store.TaskView, error)
	Tasks(ctx context.Context, q store.TaskQuery) ([]store.TaskView, map[store.TaskStatus]int, error)
	RelatedViews(ctx context.Context, id int64) ([]store.RelatedView, error)
	BlockedByAmong(ctx context.Context, ids []int64) ([]store.BlockedByEdge, error)
	FirstParents(ctx context.Context, ids []int64) ([]store.ParentView, error)
	LastMessages(ctx context.Context, ids []int64) ([]store.TaskMessage, error)
	TaskRuns(ctx context.Context, vikunjaID int64) ([]store.RunView, error)
	TaskPullRequests(ctx context.Context, vikunjaID int64) ([]store.PRLink, error)
	TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []store.TranscriptRecord, error)
	TaskProjects(ctx context.Context) ([]string, error)
	TaskRunStreams(ctx context.Context, vikunjaID int64, limit int) ([]store.RunStreamView, error)
	RunEvents(ctx context.Context, uid string, after int64, limit int) ([]store.StoredRunEvent, error)
	TaskUsage(ctx context.Context, vikunjaID int64, limit int) (store.TaskUsageView, error)
	RunSlotUse(ctx context.Context, project string) (store.SlotUse, error)
	OpenPullRequestFiles(ctx context.Context, vikunjaIDs []int64) (map[int64][]string, error)
	// VikunjaTaskID and TaskAttachments read what the Vikunja import
	// wrote: the task of a former Vikunja id, a task's attachments.
	VikunjaTaskID(ctx context.Context, vikunjaID int64) (int64, error)
	TaskAttachments(ctx context.Context, id int64) ([]store.StoredAttachment, error)
	// AcceptWebCommand is the only write: the board's commands.
	AcceptWebCommand(ctx context.Context, c event.Command) (string, bool, error)
}
