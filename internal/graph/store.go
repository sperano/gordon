package graph

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// Store is what the resolvers read (internal/store's web reads).
type Store interface {
	TaskView(ctx context.Context, id int64) (store.TaskView, error)
	Tasks(ctx context.Context, q store.TaskQuery) ([]store.TaskView, map[store.TaskStatus]int, error)
	RelatedViews(ctx context.Context, id int64) ([]store.RelatedView, error)
	BlockedByAmong(ctx context.Context, ids []int64) ([]store.BlockedByEdge, error)
	TaskRuns(ctx context.Context, vikunjaID int64) ([]store.RunView, error)
	TaskPullRequests(ctx context.Context, vikunjaID int64) ([]store.PRLink, error)
	TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []store.TranscriptRecord, error)
	TaskProjects(ctx context.Context) ([]string, error)
	TaskRunStreams(ctx context.Context, vikunjaID int64, limit int) ([]store.RunStreamView, error)
	RunEvents(ctx context.Context, uid string, after int64, limit int) ([]store.StoredRunEvent, error)
}
