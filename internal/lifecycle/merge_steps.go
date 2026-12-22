package lifecycle

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
)

// pendingMergeSteps is the latest after-merge steps message on the
// task's thread, false when it has none or Gordon already reposted it
// (at an earlier PR's merge).
func pendingMergeSteps(all []event.TaskComment) (event.TaskComment, bool) {
	c, ok := notice.LatestMergeSteps(all)
	if !ok || notice.MergeStepsReposted(all, c) {
		return event.TaskComment{}, false
	}
	return c, true
}

// mergeStepsText reposts the pending steps message for the merged PR the
// detail names; "" when there is none.
func (e *Executor) mergeStepsText(ctx context.Context, a action.Action, task int64) (string, error) {
	url, err := notice.PRURL(a.Detail)
	if err != nil {
		return "", outcome.Permanent(fmt.Errorf("%s detail: %w", a.Value, err))
	}
	all, err := e.comments(ctx, task)
	if err != nil {
		return "", err
	}
	c, ok := pendingMergeSteps(all)
	if !ok {
		return "", nil
	}
	// The repost links the task's page in the web app, which shows the
	// steps message.
	link, err := e.Links.TaskPage(ctx, task)
	if err != nil {
		return "", err
	}
	return notice.MergeStepsText(url, link, c), nil
}
