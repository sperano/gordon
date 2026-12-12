package runstream

import (
	"context"
	"log/slog"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// BuildLabel is the label fonderie puts on each image-build Task it
// creates, valued with the build's id (fonderie's DEPLOYMENT.md, "Task
// template"); its presence selects the build Tasks.
const BuildLabel = "fonderie.spe.quebec/build"

// TaskLister lists the Kelos Tasks matching a label selector.
type TaskLister interface {
	List(ctx context.Context, selector string) ([]kelos.Task, error)
}

// BuildRecorder records a stream to follow for each build Task.
type BuildRecorder interface {
	RecordBuildStreams(ctx context.Context, tasks []store.BuildTask) (int64, error)
}

// Builds finds fonderie's build Tasks, so that their output is followed
// and stored as a task's runs' is: they belong to no task, so the runs
// table never names them.
type Builds struct {
	Tasks TaskLister
	Store BuildRecorder
	Log   *slog.Logger
}

// Discover records a stream for each build Task the namespace holds
// that the store does not; a failure is logged and the next tick lists
// again.
func (b *Builds) Discover(ctx context.Context) {
	tasks, err := b.Tasks.List(ctx, BuildLabel)
	if err != nil {
		b.Log.Warn("build task list failed", "error", err)
		return
	}
	builds := make([]store.BuildTask, 0, len(tasks))
	for _, t := range tasks {
		builds = append(builds, store.BuildTask{UID: t.Metadata.UID, Name: t.Metadata.Name})
	}
	if _, err := b.Store.RecordBuildStreams(ctx, builds); err != nil {
		b.Log.Warn("build stream record failed", "error", err)
	}
}
