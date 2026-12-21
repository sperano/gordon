package buildrun

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
)

// LiveTasks is the scheduler's buildqueue.LiveTasks: the build Tasks
// (buildtask.LabelBuild, naming a build attempt) that have not ended,
// Tasks being deleted included, as their pods may still run.
type LiveTasks struct {
	Kelos TaskLister
}

// Live lists them, in the list's order.
func (l LiveTasks) Live(ctx context.Context) ([]buildqueue.TaskRef, error) {
	tasks, err := l.Kelos.List(ctx, buildtask.LabelBuild)
	if err != nil {
		return nil, fmt.Errorf("list build tasks: %w", err)
	}
	var out []buildqueue.TaskRef
	for _, t := range tasks {
		owner, ok := buildtask.OwnerOf(t)
		if !ok || t.Finished() {
			continue
		}
		out = append(out, buildqueue.TaskRef{BuildID: owner.BuildID, TaskName: t.Metadata.Name, TaskUID: t.Metadata.UID})
	}
	return out, nil
}
