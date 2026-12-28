package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// ToolProposePlan proposes a new revision of a task's plan.
const ToolProposePlan = "propose_plan"

// Bounds of a plan revision's lists, which the owner reads in full.
const (
	// MaxPlanListItems bounds each of a revision's lists (exclusions,
	// acceptance criteria, assumptions, open questions).
	MaxPlanListItems = 32
	// MaxPlanListItemText bounds one list item, in bytes.
	MaxPlanListItemText = 2 << 10
)

// PlanWriter records a plan revision an ask proposes
// (store.Store.ProposePlan): numbered per task, immutable, refused with
// the store's plan errors.
type PlanWriter interface {
	ProposePlan(ctx context.Context, task int64, rev route.PlanRevision, author, request string) (int, error)
}

// PlanProposed answers propose_plan: the task and the number its
// revision took.
type PlanProposed struct {
	TaskID   int64 `json:"task_id"`
	Revision int   `json:"revision"`
}

// proposePlanArgs are propose_plan's arguments. Task and Children are
// nil when the call leaves them out: exactly one is given.
type proposePlanArgs struct {
	TaskID      int64           `json:"task_id"`
	Title       string          `json:"title"`
	Brief       string          `json:"brief"`
	Outcome     string          `json:"outcome"`
	Scope       string          `json:"scope"`
	Exclusions  []string        `json:"exclusions"`
	Acceptance  []string        `json:"acceptance_criteria"`
	Assumptions []string        `json:"assumptions"`
	Questions   []string        `json:"open_questions"`
	Task        *planTaskArgs   `json:"task"`
	Children    []planChildArgs `json:"children"`
}

// planTaskArgs are the choices of a one-task plan and why.
type planTaskArgs struct {
	Agent     string `json:"agent"`
	Effort    string `json:"effort"`
	Cores     string `json:"cores"`
	Memory    string `json:"memory"`
	Rationale string `json:"rationale"`
}

// planChildArgs is one child of a children plan.
type planChildArgs struct {
	Title     string `json:"title"`
	Brief     string `json:"brief"`
	Agent     string `json:"agent"`
	Effort    string `json:"effort"`
	Cores     string `json:"cores"`
	Memory    string `json:"memory"`
	BlockedBy []int  `json:"blocked_by"`
}

// Refusals of propose_plan.
const (
	errPlanShape      = "give exactly one of task (one task implements the plan) and children (a split into subtasks)"
	errPlanChildren   = "children takes 1 to %d subtasks"
	errPlanArchived   = "task %d is archived (read-only): its plan is not proposed"
	errPlanClosed     = "task %d is done or closed: its plan is not proposed"
	errPlanNotDo      = "task %d is not a do task: a plan is implemented by do runs"
	errPlanApproved   = "task %d's plan is approved already: a revision cannot follow the approved one"
	errPlanLimit      = "task %d's plan has its %d revisions: the owner approves or keeps one of them"
	errPlanUnavailRos = "the agent roster is unavailable here: a plan's choices cannot be checked"
)

// planTools are the plan tools, in askToolList's order.
var planTools = []askOwnerTool{proposePlanTool()}

// choiceStringProperty is a plan choice's property: a name from
// list_agents, "" for the inherited default.
func choiceStringProperty(what string, max int) map[string]any {
	return map[string]any{"type": "string", "maxLength": max,
		"description": what + " as list_agents names it; \"\": the inherited default."}
}

// planTextProperty is an optional text of a revision.
func planTextProperty(what string) map[string]any {
	return map[string]any{"type": "string", "maxLength": event.MaxSubtaskDescText, "description": what}
}

// planListProperty is an optional list of short texts of a revision.
func planListProperty(what string) map[string]any {
	return map[string]any{"type": "array", "maxItems": MaxPlanListItems,
		"items": map[string]any{"type": "string", "maxLength": MaxPlanListItemText}, "description": what}
}

// planChoiceProperties are the agent, effort, cores and memory properties.
func planChoiceProperties() map[string]any {
	return map[string]any{
		"agent":  choiceStringProperty("Agent variant", event.MaxAgentLength),
		"effort": choiceStringProperty("Effort its runner accepts", event.MaxChoiceLength),
		"cores":  choiceStringProperty("Cores choice", event.MaxChoiceLength),
		"memory": choiceStringProperty("Memory choice", event.MaxChoiceLength),
	}
}

// planShapeProperties are propose_plan's task and children properties.
func planShapeProperties() (task, children map[string]any) {
	taskProps := planChoiceProperties()
	taskProps["rationale"] = planTextProperty("Why these choices fit the work.")
	task = map[string]any{"type": "object", "additionalProperties": false, "properties": taskProps,
		"description": "One task implements the plan, with these choices (all optional)."}
	childProps := planChoiceProperties()
	childProps["title"] = map[string]any{"type": "string", "minLength": 1, "maxLength": event.MaxSubtaskTitle}
	childProps["brief"] = planTextProperty("The child's brief, Markdown.")
	childProps["blocked_by"] = map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0},
		"description": "Positions (from 0) of earlier children this one waits for, each once."}
	children = map[string]any{"type": "array", "minItems": 1, "maxItems": event.MaxSubtasksPerCommand,
		"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"title"},
			"properties": childProps},
		"description": "The plan split into these subtasks, in order; the task itself gets no run."}
	return task, children
}

// proposePlanTool is propose_plan: written at once (no command, no
// request_id), its author the ask's agent.
func proposePlanTool() askOwnerTool {
	task, children := planShapeProperties()
	def := tool{Name: ToolProposePlan, Title: "Propose plan", Description: "For the owner: propose a new revision " +
		"of the task's plan, which only the owner approves (approve-plan) or keeps for later. It never approves, " +
		"starts or creates anything, and a revision is never changed: propose another to change it. Give " +
		"exactly one of task (one task implements the plan) and children (a split into subtasks, each with " +
		"the earlier ones it waits for); prefer one task when one coherent pull request delivers the outcome. " +
		"The choices (agent, effort, cores, memory) are names from list_agents, \"\" for the inherited " +
		"default; a name that is not configured is refused. Send it only when the owner's message asks for it. " +
		"A task that is archived, closed, no do task or " +
		fmt.Sprintf("whose plan is approved is refused, and so is a revision past %d per task.",
			store.MaxPlanRevisionsPerTask),
		InputSchema: map[string]any{"type": "object", "additionalProperties": false,
			"required": []string{"title", "brief"}, "properties": map[string]any{
				"task_id":             ownerTaskIDProperty,
				"title":               map[string]any{"type": "string", "minLength": 1, "maxLength": event.MaxSubtaskTitle},
				"brief":               planTextProperty("What the work is, Markdown (GitHub flavour): the task's new description once approved."),
				"outcome":             planTextProperty("The outcome the plan delivers."),
				"scope":               planTextProperty("What is in scope."),
				"exclusions":          planListProperty("What is out of scope."),
				"acceptance_criteria": planListProperty("How the owner knows it is done."),
				"assumptions":         planListProperty("What the plan assumes."),
				"open_questions":      planListProperty("What the owner should answer or decide."),
				"task":                task,
				"children":            children,
			}},
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false,
			"openWorldHint": false}}
	return askOwnerTool{def: def, direct: true, run: func(s *Server) runner { return s.proposePlan }}
}

// proposePlan is propose_plan's runner.
func (s *Server) proposePlan(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	agent := askerOf(ctx)
	if agent == "" {
		return nil, fail(ResultRefused, errNotAsk)
	}
	if s.reads.Plans == nil {
		return nil, fail(ResultUnavailable, "plan proposals unavailable here")
	}
	var a proposePlanArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if msg := a.check(); msg != "" {
		return nil, invalid("%s", msg)
	}
	t, terr := s.target(ctx, task, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	request := planOf(ctx)
	if request != "" && t.ID != task {
		return nil, fail(ResultRefused, errPlanOtherTask, task)
	}
	if terr := s.checkPlanChoices(ctx, t.Row.Project, a.choiceSets()); terr != nil {
		return nil, terr
	}
	n, err := s.reads.Plans.ProposePlan(ctx, t.ID, a.revision(), agent, request)
	switch {
	case errors.Is(err, store.ErrPlanningSuperseded):
		return nil, fail(ResultRefused, errPlanSuperseded, t.ID)
	case errors.Is(err, store.ErrTaskArchived):
		return nil, fail(ResultRefused, errPlanArchived, t.ID)
	case errors.Is(err, store.ErrPlanTaskClosed):
		return nil, fail(ResultRefused, errPlanClosed, t.ID)
	case errors.Is(err, store.ErrNotDoTask):
		return nil, fail(ResultRefused, errPlanNotDo, t.ID)
	case errors.Is(err, store.ErrPlanApproved):
		return nil, fail(ResultRefused, errPlanApproved, t.ID)
	case errors.Is(err, store.ErrPlanLimit):
		return nil, fail(ResultRefused, errPlanLimit, t.ID, store.MaxPlanRevisionsPerTask)
	case errors.Is(err, store.ErrNoTask):
		return nil, fail(ResultNotFound, "task %d not found", t.ID)
	case err != nil:
		return nil, s.unavailable("task plan", err)
	}
	return structured(PlanProposed{TaskID: t.ID, Revision: n}), nil
}

// revision is the revision a's arguments propose (its number is the
// store's).
func (a proposePlanArgs) revision() route.PlanRevision {
	rev := route.PlanRevision{Title: a.Title, Brief: a.Brief, Outcome: a.Outcome, Scope: a.Scope,
		Exclusions: a.Exclusions, Acceptance: a.Acceptance, Assumptions: a.Assumptions, Questions: a.Questions}
	if a.Task != nil {
		rev.Shape = route.PlanShapeTask
		rev.Task = route.PlanChoices{Agent: a.Task.Agent, Effort: a.Task.Effort, Cores: a.Task.Cores,
			Memory: a.Task.Memory}
		rev.Rationale = a.Task.Rationale
		return rev
	}
	rev.Shape = route.PlanShapeChildren
	for _, c := range a.Children {
		rev.Children = append(rev.Children, route.PlanChild{Title: c.Title, Brief: c.Brief,
			PlanChoices: route.PlanChoices{Agent: c.Agent, Effort: c.Effort, Cores: c.Cores, Memory: c.Memory},
			BlockedBy:   c.BlockedBy})
	}
	return rev
}

// check is the refusal of a's arguments that need no configuration, ""
// when they are fine.
func (a proposePlanArgs) check() string {
	for _, f := range []struct {
		name, text string
		max        int
		required   bool
	}{
		{"title", a.Title, event.MaxSubtaskTitle, true}, {"brief", a.Brief, event.MaxSubtaskDescText, true},
		{"outcome", a.Outcome, event.MaxSubtaskDescText, false}, {"scope", a.Scope, event.MaxSubtaskDescText, false},
	} {
		if msg := checkPlanText(f.name, f.text, f.max, f.required); msg != "" {
			return msg
		}
	}
	for _, l := range []struct {
		name  string
		items []string
	}{{"exclusions", a.Exclusions}, {"acceptance_criteria", a.Acceptance}, {"assumptions", a.Assumptions},
		{"open_questions", a.Questions}} {
		if msg := checkPlanList(l.name, l.items); msg != "" {
			return msg
		}
	}
	if (a.Task == nil) == (a.Children == nil) {
		return errPlanShape
	}
	if a.Task != nil {
		return checkPlanText("task.rationale", a.Task.Rationale, event.MaxSubtaskDescText, false)
	}
	return a.checkChildren()
}

// checkChildren is the refusal of a's children, "" when they are fine.
func (a proposePlanArgs) checkChildren() string {
	if len(a.Children) == 0 || len(a.Children) > event.MaxSubtasksPerCommand {
		return fmt.Sprintf(errPlanChildren, event.MaxSubtasksPerCommand)
	}
	for i, c := range a.Children {
		at := fmt.Sprintf("children[%d].", i)
		if msg := checkPlanText(at+"title", c.Title, event.MaxSubtaskTitle, true); msg != "" {
			return msg
		}
		if msg := checkPlanText(at+"brief", c.Brief, event.MaxSubtaskDescText, false); msg != "" {
			return msg
		}
		for j, b := range c.BlockedBy {
			switch {
			case b < 0 || b >= i:
				return fmt.Sprintf("%sblocked_by %d: a child waits only for an earlier one", at, b)
			case slices.Contains(c.BlockedBy[:j], b):
				return fmt.Sprintf("%sblocked_by %d is named twice", at, b)
			}
		}
	}
	return ""
}

// checkPlanText is the refusal of a text of at most max bytes, UTF-8
// without NUL, and not blank when required; "" when it is fine.
func checkPlanText(name, s string, max int, required bool) string {
	switch {
	case required && strings.TrimSpace(s) == "":
		return name + " is required"
	case len(s) > max:
		return fmt.Sprintf("%s is over %d bytes", name, max)
	case !utf8.ValidString(s) || strings.ContainsRune(s, 0):
		return name + " must be UTF-8 text without NUL"
	}
	return ""
}

// checkPlanList is the refusal of a list of at most MaxPlanListItems
// non-blank items; "" when it is fine.
func checkPlanList(name string, items []string) string {
	if len(items) > MaxPlanListItems {
		return fmt.Sprintf("%s takes at most %d items", name, MaxPlanListItems)
	}
	for i, item := range items {
		if msg := checkPlanText(fmt.Sprintf("%s[%d]", name, i), item, MaxPlanListItemText, true); msg != "" {
			return msg
		}
	}
	return ""
}
