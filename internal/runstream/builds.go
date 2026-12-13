package runstream

import (
	"context"
	"log/slog"

	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// BuildLabel is the label fonderie puts on each image-build Task it
// creates, valued with the build's id (fonderie's DEPLOYMENT.md, "Task
// template"); its presence selects the build Tasks.
const BuildLabel = "fonderie.spe.quebec/build"

// BuildLabels select the build Tasks: fonderie's, and those Gordon's
// image build scheduler creates (buildtask.LabelBuild).
var BuildLabels = []string{BuildLabel, buildtask.LabelBuild}

// TaskLister lists the Kelos Tasks matching a label selector.
type TaskLister interface {
	List(ctx context.Context, selector string) ([]kelos.Task, error)
}

// BuildRecorder records a stream to follow for each build Task.
type BuildRecorder interface {
	RecordBuildStreams(ctx context.Context, tasks []store.BuildTask) (int64, error)
}

// Builds finds the image build Tasks (fonderie's and Gordon's), so that
// their output is followed and stored as a task's runs' is: they belong
// to no task, so the runs table never names them.
type Builds struct {
	Tasks TaskLister
	Store BuildRecorder
	Log   *slog.Logger
}

// Discover records a stream for each build Task the namespace holds
// that the store does not, listed by each of BuildLabels; a failed list
// is logged, the other's Tasks still recorded, and the next tick lists
// again.
func (b *Builds) Discover(ctx context.Context) {
	var builds []store.BuildTask
	listed := false
	for _, label := range BuildLabels {
		tasks, err := b.Tasks.List(ctx, label)
		if err != nil {
			b.Log.Warn("build task list failed", "label", label, "error", err)
			continue
		}
		listed = true
		for _, t := range tasks {
			builds = append(builds, store.BuildTask{UID: t.Metadata.UID, Name: t.Metadata.Name})
		}
	}
	if !listed {
		return
	}
	if _, err := b.Store.RecordBuildStreams(ctx, builds); err != nil {
		b.Log.Warn("build stream record failed", "error", err)
	}
}
