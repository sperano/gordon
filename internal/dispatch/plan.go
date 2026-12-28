package dispatch

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// CodeNoPlanRequest refuses a plan run whose delivery is not the
// plan-run of its identity's planning request, or whose planning token
// cannot be minted.
const CodeNoPlanRequest = "no-plan-request"

// MCPPlanTokenSecretKey is the key of a plan run's planning token in its
// task's MCP token Secret (MCPTokenSecret): a plan run reads the planning
// token there (the mcp_token_key variable), and the task's token stays
// under MCPTokenSecretKey for the task's other runs.
const MCPPlanTokenSecretKey = "plan-token"

// PlanDataKey is the template datum a task-plan Task template must quote:
// the planning request's instructions and the owner's text
// (route.PlanText).
const PlanDataKey = ".plan"

// planData are a plan run's fields: plan, the planning request's
// instructions and the owner's plan-now text (route.PlanText), also its
// Body, and mcp_token, its planning token (a TokenMinter's MintPlan: it
// reads the task and proposes its plan, nothing else), under
// MCPPlanTokenSecretKey. A run whose delivery is not its request's
// plan-run is refused, never rendered without its request.
func (b Builder) planData(d Data, in Input) error {
	id, c := in.Run.Identity, in.Event.Command
	if c == nil || c.Name != event.CommandPlanRun || c.PlanRequest != id.PlanRequest || id.PlanRequest == "" {
		return refuse(CodeNoPlanRequest, "planning request of %s", in.Run.Name)
	}
	text := route.PlanText(c.Text)
	d["plan"], d["Body"] = text, text
	if b.MCPTokens == nil {
		return nil
	}
	token, err := b.MCPTokens.MintPlan(id.TaskID, id.Variant, id.PlanRequest)
	if err != nil {
		return refuse(CodeNoPlanRequest, "planning token of %s: %v", in.Run.Name, err)
	}
	d["mcp_token"], d["mcp_token_key"] = token, MCPPlanTokenSecretKey
	return nil
}

// unplanned fails the planning request of a decision whose plan run
// could not be built (its family rejected): the request was handed to
// the run, which nothing else will settle.
func unplanned(dec *route.Decision) {
	c := dec.Planning
	if c == nil || c.Run == "" {
		return
	}
	for _, fd := range dec.Families {
		if fd.Family == run.TaskPlan && fd.Outcome == route.Reject {
			dec.Planning = route.PlanRunRefused(c.Task, c.Request)
			return
		}
	}
}
