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

// pendingMergeSteps is the task's latest after-merge steps comment,
// false when it has none or Gordon already reposted it (at an earlier
// PR's merge).
func (e *Executor) pendingMergeSteps(ctx context.Context, task int64) (event.TaskComment, bool, error) {
	cs, err := e.W.Comments(ctx, task)
	if err != nil {
		return event.TaskComment{}, false, err
	}
	all := make([]event.TaskComment, len(cs))
	for i, c := range cs {
		all[i] = event.TaskComment{ID: c.ID, Author: c.Author.Username, Body: c.Comment}
	}
	service := e.Policy.VikunjaServiceUser
	c, ok := notice.LatestMergeSteps(all, service)
	if !ok || notice.MergeStepsReposted(notice.Trusted(all, service), c.ID) {
		return event.TaskComment{}, false, nil
	}
	return c, true, nil
}

// mergeStepsText reposts the pending steps comment for the merged PR the
// detail names; "" when there is none.
func (e *Executor) mergeStepsText(ctx context.Context, a action.Action, task int64) (string, error) {
	url, err := notice.PRURL(a.Detail)
	if err != nil {
		return "", worker.Permanent(fmt.Errorf("%s detail: %w", a.Value, err))
	}
	c, ok, err := e.pendingMergeSteps(ctx, task)
	if err != nil || !ok {
		return "", err
	}
	link := fmt.Sprintf("%s/tasks/%d#comment-%d", strings.TrimRight(e.Policy.VikunjaWebURL, "/"), task, c.ID)
	return notice.MergeStepsText(url, link, c), nil
}
