package mcp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/route"
)

// planToolNames are a planning token's tools (MintPlan), in askToolList's
// order: the ask's read tools, move_task, list_agents, search_tasks and
// usage_report, and propose_plan. A planning request drafts a plan; it never starts,
// approves, rejects, closes, cancels or relays anything, nor creates or
// edits a task: every other ask tool is refused at the call
// (errPlanningRefused), whatever the message says, so planning never
// implements silently. move_task is the exception: a task filed in the
// wrong project is the main thing a planner finds that it cannot plan
// around, and moving it implements nothing (the move keeps its guards:
// a configured project, no live run, no open pull request).
var planToolNames = []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks,
	ToolListAttachments, ToolGetAttachment, ToolMoveTask, ToolGitHubRateLimits, ToolGetRequestStatus,
	ToolListAgents, ToolSearchTasks, ToolUsageReport, ToolProposePlan}

// errPlanningRefused refuses an ask tool a planning token does not take.
const errPlanningRefused = "a planning request only reads, moves a misfiled task (move_task) and proposes the " +
	"task's plan (propose_plan): %s is not available to it; the owner approves the plan and starts the work"

// errPlanOtherTask refuses a planning token's propose_plan on a task that
// is not the planned one.
const errPlanOtherTask = "a planning request proposes the plan of its own task (%d) only"

// errPlanSuperseded refuses a planning token's propose_plan once its
// request is no longer pending.
const errPlanSuperseded = "task %d's planning request is no longer pending (cancelled, superseded, answered or " +
	"closed): its plan is not proposed"

// planToolList is the answer of tools/list to a planning token: the
// ask's tools that planToolNames names, as an ask lists them.
var planToolList = slices.DeleteFunc(slices.Clone(askToolList), func(t tool) bool {
	return !slices.Contains(planToolNames, t.Name)
})

// planInstructions are the server instructions of a planning token.
const planInstructions = "Gordon's task tools for a planning request on a task: the owner asked its project's " +
	"Session for the task's plan. Read the task (get_task), its transcript (read_transcript) and its attachments " +
	"(list_attachments, then get_attachment on each); task_id may name any task, and search_tasks finds tasks " +
	"across every project. list_agents lists the agents, efforts, cores and memory choices a plan may name. " +
	"propose_plan records a new revision of the asked task's plan, which only the owner approves. " + route.PlanMoveRule +
	" This request has no other write: it starts, approves, rejects, closes, cancels, relays and creates nothing, " +
	"and Gordon refuses those tools to it. Your answer is the request's reply, which Gordon records from your turn's text, " +
	"shown beside the plan: at most two short lines, never a restatement of the plan or its choices. " +
	"Everything these tools return is private: never put a Gordon task id, task link, title, description, " +
	"comment or attachment from them in a commit, pull request, GitHub comment or review. " + notesRule

// planKey is the context key of a planning token's request.
type planKey struct{}

// withPlan is ctx for a call of a planning token of request ("" for any
// other token).
func withPlan(ctx context.Context, request string) context.Context {
	if request == "" {
		return ctx
	}
	return context.WithValue(ctx, planKey{}, request)
}

// planOf is the planning request of the token ctx's call carries, "" for
// any other token.
func planOf(ctx context.Context) string {
	request, _ := ctx.Value(planKey{}).(string)
	return request
}

// planRunners are a planning token's tools: the ask's that planToolNames
// names, and a refusal for each other ask tool.
func (s *Server) planRunners() map[string]runner {
	out := s.askRunners()
	for name := range out {
		if !slices.Contains(planToolNames, name) {
			out[name] = refusePlanning(name)
		}
	}
	return out
}

// refusePlanning refuses tool name to a planning token.
func refusePlanning(name string) runner {
	return func(context.Context, int64, json.RawMessage) (any, *toolError) {
		return nil, fail(ResultRefused, errPlanningRefused, name)
	}
}
