package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// fakeSteps holds each task's steps; a declaration replaces the
// declared ones.
type fakeSteps struct {
	steps    map[int64]route.Steps
	declared []any
	commands [][]string
	err      error
}

func (f *fakeSteps) TaskSteps(_ context.Context, task int64) (route.Steps, error) {
	return f.steps[task], f.err
}

func (f *fakeSteps) DeclareSteps(_ context.Context, task int64, by string, command []string, steps []profile.Step) error {
	if f.err != nil {
		return f.err
	}
	f.declared = append(f.declared, task, by)
	f.commands = append(f.commands, command)
	s := f.steps[task]
	s.Declared = steps
	f.steps[task] = s
	return nil
}

// stepsRules allowlist onboard-apply (one argument) for gordon, the own
// task's project, and read ArgoCD.
var stepsRules = StepRules{ArgoCD: true, Allowlist: profile.PostMergeSteps{
	Runner:  profile.StepRunner{Type: "opencode", Image: "steps:1", CredentialType: "none"},
	Recipes: []profile.Recipe{{Name: "onboard-apply", Profile: "steps", Projects: []string{"gordon"}, MaxArgs: 1}},
}}

// TestSetPostMergeStepsCommand: the declaration renders its lines with
// the allowlist's command.
func TestSetPostMergeStepsCommand(t *testing.T) {
	rules := stepsRules
	rules.Allowlist.Command = []string{"make", "-C", "ops"}
	f, steps := withSteps(t, rules)
	if r := f.call(ToolSetPostMergeSteps, `{"steps":[{"recipe":"onboard-apply"}]}`); r.IsError {
		t.Fatalf("set: %+v", r)
	}
	if want := [][]string{{"make", "-C", "ops"}}; !reflect.DeepEqual(steps.commands, want) {
		t.Errorf("declaration commands %v, want %v", steps.commands, want)
	}
}

// withSteps is the fixture with a steps store and rules.
func withSteps(t *testing.T, rules StepRules) (*fixture, *fakeSteps) {
	f := newFixture(t)
	steps := &fakeSteps{steps: map[int64]route.Steps{}}
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Steps: steps, StepRules: rules}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f, steps
}

func TestSetPostMergeSteps(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	r := f.call(ToolSetPostMergeSteps, `{"steps":[{"recipe":"onboard-apply","args":["plan"]},`+
		`{"recipe":"onboard-apply","after_argocd_app":"gordon"}]}`)
	if r.IsError {
		t.Fatalf("set: %+v", r)
	}
	want := []profile.Step{{Recipe: "onboard-apply", Args: []string{"plan"}}, {Recipe: "onboard-apply", AfterApp: "gordon"}}
	if got := steps.steps[ownTask].Declared; !reflect.DeepEqual(got, want) {
		t.Errorf("declared %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(steps.declared, []any{int64(ownTask), stepsDeclarer}) {
		t.Errorf("declaration %v, want the own task by the agent", steps.declared)
	}
	if !reflect.DeepEqual(steps.commands, [][]string{{"just"}}) {
		t.Errorf("declaration commands %v, want the default just", steps.commands)
	}
	var got StepsAnswer
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.TaskID != 7 || !reflect.DeepEqual(got.Declared, want) || got.Merge != nil {
		t.Errorf("answer %+v", got)
	}
	cleared := f.call(ToolSetPostMergeSteps, `{"steps":[]}`)
	if cleared.IsError || len(steps.steps[ownTask].Declared) != 0 {
		t.Errorf("clear: %+v, declared %v", cleared, steps.steps[ownTask].Declared)
	}
	if want := []string{"set_post_merge_steps/ok", "set_post_merge_steps/ok"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v", f.observed)
	}
}

func TestSetPostMergeStepsRefusals(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	for args, msg := range map[string]string{
		`{"steps":[{"recipe":"just-anything"}]}`: `step 1: recipe "just-anything" is not allowlisted for project gordon: ` +
			"a step that cannot run in-cluster stays a local step for the owner",
		`{"steps":[{"recipe":"onboard-apply","args":["a","b"]}]}`: `step 1: recipe "onboard-apply" takes at most 1 arguments`,
		`{"steps":[{"recipe":"onboard-apply","args":["; rm"]}]}`: `step 1: argument "; rm": want 1 to 200 characters of ` +
			"A-Z a-z 0-9 . _ : / = @ + , - not starting with -",
	} {
		if got := f.callError(ToolSetPostMergeSteps, args); got != msg {
			t.Errorf("%s: %q, want %q", args, got, msg)
		}
	}
	if len(steps.declared) != 0 {
		t.Errorf("refused steps declared %v", steps.declared)
	}
	noArgo := stepsRules
	noArgo.ArgoCD = false
	f, _ = withSteps(t, noArgo)
	got := f.callError(ToolSetPostMergeSteps, `{"steps":[{"recipe":"onboard-apply","after_argocd_app":"gordon"}]}`)
	if want := "step 1: after_argocd_app: Gordon does not read ArgoCD here"; got != want {
		t.Errorf("without ArgoCD %q, want %q", got, want)
	}
	f, _ = withSteps(t, StepRules{})
	got = f.callError(ToolSetPostMergeSteps, `{"steps":[]}`)
	if want := "post-merge steps are off here: list the steps for the owner instead"; got != want {
		t.Errorf("off %q, want %q", got, want)
	}
	a := f.rpc("tools/call", `{"name":"set_post_merge_steps","arguments":{}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "steps is required" {
		t.Errorf("no steps: %+v", a.Error)
	}
	a = f.rpc("tools/call", `{"name":"set_post_merge_steps","arguments":{"steps":[],"task_id":9}}`)
	if a.Error == nil || a.Error.Message != `invalid arguments: json: unknown field "task_id"` {
		t.Errorf("another task's steps: %+v", a.Error)
	}
}

func TestPostMergeStepsUnavailable(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	steps.err = errors.New("db down")
	if got := f.callError(ToolSetPostMergeSteps, `{"steps":[]}`); got != "post-merge steps unavailable, retry later" {
		t.Errorf("declare failure %q", got)
	}
	if got := f.callError(ToolListPostMergeSteps, `{}`); got != "post-merge steps unavailable, retry later" {
		t.Errorf("read failure %q", got)
	}
	plain := newFixture(t) // no steps store
	if got := plain.callError(ToolListPostMergeSteps, `{}`); got != "post-merge steps unavailable here" {
		t.Errorf("no store %q", got)
	}
	if got := plain.observed; !reflect.DeepEqual(got, []string{"list_post_merge_steps/unavailable"}) {
		t.Errorf("observed %v", got)
	}
}

func TestListPostMergeSteps(t *testing.T) {
	f, steps := withSteps(t, stepsRules)
	merge := &route.StepsMerge{SHA: "0123456789abcdef0123456789abcdef01234567", Repository: "sperano/gordon", PR: 57,
		Steps: []route.BoundStep{{Step: profile.Step{Recipe: "onboard-apply"}, Position: 1,
			Run: route.StepRun{Name: "vik-7-gordon-step1-01234567", Attempt: 1, Finished: true, Phase: "Failed"}}}}
	steps.steps[ownTask] = route.Steps{Merge: merge}
	steps.steps[8] = route.Steps{Declared: []profile.Step{{Recipe: "onboard-apply"}}}
	var own StepsAnswer
	if err := json.Unmarshal(f.call(ToolListPostMergeSteps, `{}`).StructuredContent, &own); err != nil {
		t.Fatal(err)
	}
	want := StepsAnswer{TaskID: 7, Declared: []profile.Step{},
		Merge: &StepsMerge{Commit: merge.SHA, PullRequest: "sperano/gordon#57", Steps: merge.Steps}}
	if !reflect.DeepEqual(own, want) {
		t.Errorf("own %+v, want %+v", own, want)
	}
	var parent StepsAnswer
	if err := json.Unmarshal(f.call(ToolListPostMergeSteps, `{"task_id":8}`).StructuredContent, &parent); err != nil {
		t.Fatal(err)
	}
	if parent.TaskID != 8 || len(parent.Declared) != 1 || parent.Merge != nil {
		t.Errorf("parent %+v", parent)
	}
	if got := f.callError(ToolListPostMergeSteps, `{"task_id":10}`); got != "task 10 is neither your task nor directly related to it" {
		t.Errorf("unrelated %q", got)
	}
}
