package dispatch_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The post-merge steps of the fixture's gordon project: onboard-apply,
// run as the steps-onboard profile, which grants one Secret.
const (
	stepsProfile        = "steps-onboard"
	stepsServiceAccount = "kelos-steps-onboard"
	stepsSecret         = "kelos-onboard-github"
	stepsPrompt         = "step {{.step}}/{{.steps}} attempt {{.attempt}}: just {{.recipe}}" +
		"{{range .args}} {{.}}{{end}} on {{.repository}}@{{.merge_sha}} (#{{.pr}}, task {{.task}}) {{.args_json}}"
)

func stepsRouting() profile.Config {
	c := profiletest.Defaults()
	c.Profiles[stepsProfile] = profile.Profile{ServiceAccount: stepsServiceAccount,
		Capabilities: []profile.Capability{profile.PostMergeStep, "github-write"}}
	c.PostMergeSteps = profile.PostMergeSteps{
		Runner:  profile.StepRunner{Type: "opencode", Image: "ericsperano/kelos-steps:1", CredentialType: "none"},
		Recipes: []profile.Recipe{{Name: "onboard-apply", Profile: stepsProfile, Projects: []string{"gordon"}, MaxArgs: 2}},
	}
	return c
}

// stepsFixture is the fixture with the post-merge-steps family and the
// step profile's Secret, whose env names it.
func stepsFixture(t *testing.T, prompt string) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	env := json.RawMessage(`{"name":"GITHUB_TOKEN","valueFrom":{"secretKeyRef":{"name":"` + stepsSecret + `","key":"token"}}}`)
	cfg.Families[run.PostMergeSteps] = dispatch.Family{Prompt: prompt}
	cfg.Profiles[stepsProfile] = dispatch.ProfileSpec{Secrets: []string{stepsSecret},
		Pod: dispatch.Pod{Env: []json.RawMessage{env}}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("steps fixture refused: %v", err)
	}
	return cfg
}

// stepsSample is an update of the gordon task whose first step of merge
// headSHA succeeded: its second step runs.
func stepsSample() sample {
	s := taskUpdated(blockedTask(gordonID, "in progress"), "claude-opus")
	// A merged task waits for no blocker: no start.
	s.state.Task.Relations = event.Relations{}
	s.state.Steps = &route.Steps{Merge: &route.StepsMerge{SHA: headSHA, Repository: "sperano/gordon", PR: prNumber,
		Steps: []route.BoundStep{
			{Step: profile.Step{Recipe: "onboard-apply"}, Position: 1,
				Run: route.StepRun{Name: "s1", Attempt: 1, Finished: true, Phase: kelos.PhaseSucceeded}},
			{Step: profile.Step{Recipe: "onboard-apply", Args: []string{"apply", "repo=gordon"}}, Position: 2},
		}}}
	return s
}

func TestPostMergeStepTask(t *testing.T) {
	rn, fd := preparedWith(t, stepsRouting(), stepsFixture(t, stepsPrompt), stepsSample(), run.PostMergeSteps)
	if fd.Outcome != route.Dispatch || rn.Task == nil {
		t.Fatalf("step run %s %s, task %v", fd.Outcome, fd.Reason, rn.Task)
	}
	task := rn.Task
	w := task.Spec.Worker
	if task.Metadata.Name != "grdn-2051-gordon-step2-01234567" || task.Spec.Branch != "" || task.WorkspaceName() != "gordon" ||
		w.Type != "opencode" || w.Image != "ericsperano/kelos-steps:1" || w.Model != "" || w.Effort != "" ||
		w.Credentials == nil || w.Credentials.Type != "none" || w.Credentials.SecretRef != nil ||
		w.PodOverrides.ServiceAccountName != stepsServiceAccount || len(w.AgentConfigRefs) != 0 {
		t.Fatalf("step Task %s branch %q workspace %q worker %+v", task.Metadata.Name, task.Spec.Branch,
			task.WorkspaceName(), w)
	}
	labels := task.Metadata.Labels
	if labels[dispatch.ProfileLabel] != stepsProfile || labels[dispatch.ModeLabel] != "model-free" {
		t.Errorf("labels %v", labels)
	}
	if v, ok := labels[dispatch.VariantLabel]; ok {
		t.Errorf("a step Task carries the variant label %q", v)
	}
	want := `step 2/2 attempt 1: just onboard-apply apply repo=gordon on sperano/gordon@` + headSHA +
		` (#7, task 2051) ["apply","repo=gordon"]`
	if task.Spec.Prompt != want {
		t.Errorf("prompt\n got %s\nwant %s", task.Spec.Prompt, want)
	}
}

// TestPostMergeStepTaskCommand: the template gets the step's whole
// command line, the routing file's command first.
func TestPostMergeStepTaskCommand(t *testing.T) {
	const prompt = "{{range .command}}[{{.}}]{{end}} {{.command_json}}"
	cases := map[string]struct {
		command []string
		want    string
	}{
		"default": {nil, `[just][onboard-apply][apply][repo=gordon] ["just","onboard-apply","apply","repo=gordon"]`},
		"configured": {[]string{"make", "-C", "ops"},
			`[make][-C][ops][onboard-apply][apply][repo=gordon] ["make","-C","ops","onboard-apply","apply","repo=gordon"]`},
	}
	for name, c := range cases {
		routing := stepsRouting()
		routing.PostMergeSteps.Command = c.command
		rn, fd := preparedWith(t, routing, stepsFixture(t, prompt), stepsSample(), run.PostMergeSteps)
		if fd.Outcome != route.Dispatch || rn.Task == nil {
			t.Fatalf("%s: step run %s %s", name, fd.Outcome, fd.Reason)
		}
		if rn.Task.Spec.Prompt != c.want {
			t.Errorf("%s: prompt\n got %s\nwant %s", name, rn.Task.Spec.Prompt, c.want)
		}
	}
}

// TestPostMergeStepTaskGetsNoMCPToken: a step runs no agent, so its
// Task gets no MCP token even when the builder mints them, and a
// template naming one is refused.
func TestPostMergeStepTaskGetsNoMCPToken(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: stepsRouting(), Config: stepsFixture(t, stepsPrompt), MCPTokens: minter{&minted}}
	if fd := decided(t, b, stepsSample(), run.PostMergeSteps); fd.Outcome != route.Dispatch {
		t.Fatalf("step Task: %s %q", fd.Outcome, fd.Reason)
	}
	if len(minted) != 0 {
		t.Fatalf("minted MCP tokens for tasks %v, want none for a step run", minted)
	}
	b.Config = stepsFixture(t, "{{.mcp_token}}")
	fd := decided(t, b, stepsSample(), run.PostMergeSteps)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate {
		t.Fatalf("step Task naming mcp_token: %s %q", fd.Outcome, fd.Reason)
	}
	if len(minted) != 0 {
		t.Fatalf("minted MCP tokens for tasks %v, want none for a step run", minted)
	}
}

// otherMerge is a merge commit the sample's steps are not bound to.
const otherMerge = "89abcdef0123456789abcdef0123456789abcdef"

// TestPostMergeStepNeedsItsBoundStep: the step's fields come from the
// task's bound steps; a run whose step they lack is refused.
func TestPostMergeStepNeedsItsBoundStep(t *testing.T) {
	b := dispatch.Builder{Routing: stepsRouting(), Config: stepsFixture(t, stepsPrompt)}
	prof, err := stepsRouting().ResolveStep(profile.Step{Recipe: "onboard-apply"}, "gordon")
	if err != nil {
		t.Fatal(err)
	}
	s := stepsSample()
	cases := map[string]struct {
		state route.State
		step  int
		sha   string
	}{
		"unread":      {route.State{}, 1, headSHA},
		"other step":  {s.state, 3, headSHA},
		"step zero":   {s.state, 0, headSHA},
		"other merge": {s.state, 1, otherMerge},
	}
	for name, c := range cases {
		id := run.Identity{Family: run.PostMergeSteps, Project: "gordon", Workspace: "gordon", TaskID: 2051,
			Step: c.step, Attempt: 1, HeadSHA: c.sha}
		_, err := b.Build(dispatch.Input{Run: route.Run{Name: id.Name(), Identity: id, Profile: prof}, State: c.state})
		var derr *dispatch.Error
		if !errors.As(err, &derr) || derr.Code != dispatch.CodeUnknownStep {
			t.Errorf("%s: %v, want %s", name, err, dispatch.CodeUnknownStep)
		}
	}
}
