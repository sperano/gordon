package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Steps reads and declares a task's post-merge steps (store.Store).
type Steps interface {
	TaskSteps(ctx context.Context, task int64) (route.Steps, error)
	DeclareSteps(ctx context.Context, task int64, declaredBy string, steps []profile.Step) error
	// DeclareOwnSteps is DeclareSteps, refused with
	// store.ErrStepsDeclaredByOther over steps someone else declared.
	DeclareOwnSteps(ctx context.Context, task int64, declaredBy string, steps []profile.Step) error
}

// StepRules are what a declaration is checked against: the allowlist,
// and whether Gordon reads ArgoCD (an after_argocd_app needs it).
type StepRules struct {
	Allowlist profile.PostMergeSteps
	ArgoCD    bool
}

// Post-merge steps tool names.
const (
	ToolSetPostMergeSteps  = "set_post_merge_steps"
	ToolListPostMergeSteps = "list_post_merge_steps"
)

// stepsDeclarer is who a declaration is recorded as: the token names the
// task, not the run.
const stepsDeclarer = "agent"

var stepProperty = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"recipe"},
	"properties": map[string]any{
		"recipe": map[string]any{"type": "string", "description": "An allowlisted `just` recipe."},
		"args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": profile.MaxStepArgs,
			"description": "The recipe's arguments, each one word of A-Z a-z 0-9 . _ : / = @ + , - not starting with -."},
		"after_argocd_app": map[string]any{"type": "string",
			"description": "Run only once this ArgoCD Application synced the merge commit; omit for none."},
	}}

// stepTools are the post-merge steps tools, after the read tools.
var stepTools = []tool{
	{Name: ToolSetPostMergeSteps, Title: "Set post-merge steps", Description: "Declare, in order, the steps " +
		"Gordon runs once your task's pull request merged and the owner said go, instead of an after-merge " +
		"comment: each an allowlisted `just` recipe with its arguments, optionally after an ArgoCD Application " +
		"synced the merge. Replaces the steps you declared before; an empty list clears them. A recipe Gordon " +
		"refuses (not allowlisted, or not runnable in-cluster) stays a local step for the owner.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"steps"},
			"properties": map[string]any{"steps": map[string]any{"type": "array", "items": stepProperty,
				"maxItems": profile.MaxSteps}}},
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true,
			"openWorldHint": false}},
	readTool(ToolListPostMergeSteps, "List post-merge steps", "A task's post-merge steps: those declared for "+
		"its next merge, and those of its latest merge with each one's latest run (attempt, finished, phase).", nil),
}

// withSteps answers unavailable without a steps store.
func (s *Server) withSteps(r runner) runner {
	return func(ctx context.Context, task int64, args json.RawMessage) (any, *toolError) {
		if s.reads.Steps == nil {
			return nil, fail(ResultUnavailable, "post-merge steps unavailable here")
		}
		return r(ctx, task, args)
	}
}

type setStepsArgs struct {
	Steps *[]profile.Step `json:"steps"`
}

// setPostMergeSteps declares the token's own task's steps.
func (s *Server) setPostMergeSteps(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a setStepsArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if a.Steps == nil {
		return nil, &toolError{result: ResultInvalid, msg: "steps is required", rpc: true}
	}
	if !s.reads.StepRules.Allowlist.Enabled() {
		return nil, fail(ResultInvalid, "post-merge steps are off here: list the steps for the owner instead")
	}
	t, terr := s.target(ctx, own, 0)
	if terr != nil {
		return nil, terr
	}
	steps := *a.Steps
	if err := s.reads.StepRules.Allowlist.CheckSteps(t.Row.Project, steps, s.reads.StepRules.ArgoCD); err != nil {
		return nil, fail(ResultInvalid, "%v", err)
	}
	if err := s.declareSteps(ctx, t, steps); err != nil {
		return nil, err
	}
	return s.stepsAnswer(ctx, t)
}

// declareSteps declares t's steps: as the task's agent for a task token;
// for a workstation call, as the workstation and only where it would
// replace no other declarer's steps, since its one token reaches every
// task.
func (s *Server) declareSteps(ctx context.Context, t scoped, steps []profile.Step) *toolError {
	if _, workstation := pinned(ctx); !workstation {
		if err := s.reads.Steps.DeclareSteps(ctx, t.Row.VikunjaID, stepsDeclarer, steps); err != nil {
			return s.unavailable("post-merge steps", err)
		}
		return nil
	}
	err := s.reads.Steps.DeclareOwnSteps(ctx, t.Row.VikunjaID, IdentityWorkstation, steps)
	if errors.Is(err, store.ErrStepsDeclaredByOther) {
		return fail(ResultRefused, "task %d's steps were declared by its agent: the workstation may replace "+
			"only steps it declared", t.ID)
	}
	if err != nil {
		return s.unavailable("post-merge steps", err)
	}
	return nil
}

func (s *Server) listPostMergeSteps(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a taskArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	return s.stepsAnswer(ctx, t)
}

// StepsAnswer is both steps tools' answer.
type StepsAnswer struct {
	TaskID   int64          `json:"task_id"`
	Declared []profile.Step `json:"declared"`
	// Merge is the latest merge the steps were bound to, if any.
	Merge *StepsMerge `json:"merge,omitempty"`
}

// StepsMerge is a merge's steps in an answer: the merge commit and pull
// request are public (they are GitHub's).
type StepsMerge struct {
	Commit      string            `json:"commit"`
	PullRequest string            `json:"pull_request"`
	Steps       []route.BoundStep `json:"steps"`
}

func (s *Server) stepsAnswer(ctx context.Context, t scoped) (any, *toolError) {
	steps, err := s.reads.Steps.TaskSteps(ctx, t.Row.VikunjaID)
	if err != nil {
		return nil, s.unavailable("post-merge steps", err)
	}
	out := StepsAnswer{TaskID: t.ID, Declared: steps.Declared}
	if out.Declared == nil {
		out.Declared = []profile.Step{}
	}
	if m := steps.Merge; m != nil {
		out.Merge = &StepsMerge{Commit: m.SHA, PullRequest: fmt.Sprintf("%s#%d", m.Repository, m.PR), Steps: m.Steps}
	}
	return structured(out), nil
}
