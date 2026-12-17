package mcp

import "github.com/sperano/gordon/internal/event"

// The ask-only tools that act on the task's pull request and its steps
// for the owner: a review of its latest agent pull request, its merge
// once ready and the go for its next post-merge step, as the web app's
// rereview, mergeWhenGreen and runSteps send them. None stops or closes
// anything, so none is marked destructive.
const (
	ToolRereview       = "rereview"
	ToolMergeWhenGreen = "merge_when_green"
	ToolRunSteps       = "run_steps"
)

// pullTools are the pull request tools, in askToolList's order.
var pullTools = []askOwnerTool{
	lifecycleTool(ToolRereview, "Re-review", "For the owner: review the task's latest agent pull request again "+
		"at its head, as the web app's rereview. Gordon refuses it without a pull request (no-open-pull-request), "+
		"on a closed or merged one (pull-request-closed) and on a draft (draft)."+archivedNote+ownerCommandNote,
		false, nil, event.CommandReReview),
	lifecycleTool(ToolMergeWhenGreen, "Merge when green", "For the owner: merge the task's pull request once "+
		"it is ready (its checks and reviews pass), as the web app's mergeWhenGreen. Gordon refuses it while auto "+
		"merge is not configured (auto-merge-not-configured) and on a done task (task-done); on a task whose "+
		"merge is queued already it does nothing (auto-merge-set)."+archivedNote+ownerCommandNote,
		false, nil, event.CommandMergeWhenGreen),
	lifecycleTool(ToolRunSteps, "Run post-merge steps", "For the owner: the owner's go for the task's next "+
		"post-merge step (a recipe its merged pull request declared), as the web app's runSteps: the first, or "+
		"a failed one again. Gordon refuses it while no recipe is allowlisted (post-merge-steps-off), on a done "+
		"task (task-done), with no step pending (no-pending-steps) and while the step waits for its ArgoCD "+
		"Application to sync (waiting-for-argocd); a step already running is left to finish (run-active)."+
		archivedNote+ownerCommandNote, false, nil, event.CommandRunSteps),
}
