package lifecycle

import (
	"context"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/worker"
)

// pendingMergeSteps is the latest after-merge steps comment among the
// task's comments, false when it has none or Gordon already reposted it
// (at an earlier PR's merge).
func (e *Executor) pendingMergeSteps(all []event.TaskComment) (event.TaskComment, bool) {
	service := e.Policy.VikunjaServiceUser
	c, ok := notice.LatestMergeSteps(all, service)
	if !ok || notice.MergeStepsReposted(notice.Trusted(all, service), c.ID) {
		return event.TaskComment{}, false
	}
	return c, true
}

// mergeStepsText reposts the pending steps comment for the merged PR the
// detail names; "" when there is none.
func (e *Executor) mergeStepsText(ctx context.Context, a action.Action, task int64) (string, error) {
	url, err := notice.PRURL(a.Detail)
	if err != nil {
		return "", worker.Permanent(fmt.Errorf("%s detail: %w", a.Value, err))
	}
	all, err := e.comments(ctx, task)
	if err != nil {
		return "", err
	}
	c, ok := e.pendingMergeSteps(all)
	if !ok {
		return "", nil
	}
	link := fmt.Sprintf("%s/tasks/%d#comment-%d", strings.TrimRight(e.Policy.VikunjaWebURL, "/"), task, c.ID)
	return notice.MergeStepsText(url, link, c), nil
}
