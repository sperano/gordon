package submit

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// responder reports a run that answers a task (its agent run or a
// follow-up): one of them at a time per task.
func responder(r store.SubmitRun) bool {
	return r.TaskID > 0 && slices.Contains(run.TaskFamilies, r.Family)
}

// answeredFirst holds back a responder while another run of its
// task answers it: one whose Task Kelos runs (not finished), whatever the
// store recorded yet (its create may be committed and not recorded), or
// one queued before it, so the task's messages are answered in the order
// they came (the earlier generation's inbox row first). A finished run
// whose Task Kelos still runs (cancelled, its Task not deleted yet)
// holds too.
func (e *Executor) answeredFirst(ctx context.Context, r store.SubmitRun, tasks []kelos.Task) (*Hold, error) {
	if !responder(r) {
		return nil, nil
	}
	others, err := e.Runs.TaskResponders(ctx, r.TaskID, r.Name)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, t := range tasks {
		if !t.Finished() {
			live[t.Metadata.Name] = true
		}
	}
	var earlier string
	for _, o := range others {
		if live[o.Name] {
			return taskHold(r, o.Name), nil
		}
		if earlier == "" && o.Queued && (o.InboxID < r.InboxID || o.InboxID == r.InboxID && o.Name < r.Name) {
			earlier = o.Name
		}
	}
	if earlier != "" {
		return taskHold(r, earlier), nil
	}
	return nil, nil
}

// taskHold is r held behind holder.
func taskHold(r store.SubmitRun, holder string) *Hold {
	return &Hold{Run: r.Name, Reason: HoldTask, Holder: holder}
}
