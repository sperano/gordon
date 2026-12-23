package profile

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	stepProfile = "steps-onboard"
	stepSA      = "steps-onboard"
	stepRecipe  = "onboard"
	stepProject = "vigie"
	stepMerge   = "bf18aa5"
)

func stepConfig() Config {
	c := Defaults()
	c.Version = stepMerge
	c.Profiles[stepProfile] = Profile{ServiceAccount: stepSA, Capabilities: []Capability{PostMergeStep, "github-write"}}
	c.PostMergeSteps = PostMergeSteps{
		Runner:  StepRunner{Type: "just-runner", Image: "example/steps:1", CredentialType: "none"},
		Recipes: []Recipe{{Name: stepRecipe, Profile: stepProfile, Projects: []string{stepProject}, MaxArgs: 2}},
	}
	return c
}

func TestValidatePostMergeSteps(t *testing.T) {
	recipe := func(c *Config, f func(r *Recipe)) { f(&c.PostMergeSteps.Recipes[0]) }
	projectIdx := func(c *Config, name string) int {
		for i, p := range c.Projects {
			if p.Name == name {
				return i
			}
		}
		t.Fatalf("no project %s", name)
		return -1
	}
	cases := []struct {
		name string
		edit func(c *Config)
		want string
	}{
		{"valid", func(c *Config) {}, ""},
		{"empty", func(c *Config) { *c = Defaults() }, ""},
		{"capability, no recipes", func(c *Config) { c.PostMergeSteps.Recipes = nil },
			`profile "steps-onboard" grants post-merge-step but no post_merge_steps recipe names it`},
		{"capability, other recipe", func(c *Config) {
			c.Profiles["other"] = Profile{ServiceAccount: "o", Capabilities: []Capability{PostMergeStep, "github-write"}}
		}, `profile "other" grants post-merge-step but no post_merge_steps recipe names it`},
		{"runner type", func(c *Config) { c.PostMergeSteps.Runner.Type = "" },
			"post_merge_steps: runner type, image and credential_type are required"},
		{"runner image", func(c *Config) { c.PostMergeSteps.Runner.Image = "" },
			"post_merge_steps: runner type, image and credential_type are required"},
		{"runner credential", func(c *Config) { c.PostMergeSteps.Runner.CredentialType = "" },
			"post_merge_steps: runner type, image and credential_type are required"},
		{"listed twice", func(c *Config) {
			c.PostMergeSteps.Recipes = append(c.PostMergeSteps.Recipes, c.PostMergeSteps.Recipes[0])
		},
			`post_merge_steps: recipe "onboard" is listed twice`},
		{"uppercase name", func(c *Config) { recipe(c, func(r *Recipe) { r.Name = "Onboard" }) },
			`post_merge_steps: recipe "Onboard": the name must be 1 to 63 characters of [a-z0-9_-], starting with [a-z0-9]`},
		{"leading dash", func(c *Config) { recipe(c, func(r *Recipe) { r.Name = "-onboard" }) },
			`post_merge_steps: recipe "-onboard": the name must be 1 to 63 characters of [a-z0-9_-], starting with [a-z0-9]`},
		{"64 chars", func(c *Config) { recipe(c, func(r *Recipe) { r.Name = strings.Repeat("a", 64) }) },
			`post_merge_steps: recipe "` + strings.Repeat("a", 64) + `": the name must be 1 to 63 characters of [a-z0-9_-], starting with [a-z0-9]`},
		{"63 chars", func(c *Config) { recipe(c, func(r *Recipe) { r.Name = strings.Repeat("a", 63) }) }, ""},
		{"max_args -1", func(c *Config) { recipe(c, func(r *Recipe) { r.MaxArgs = -1 }) },
			`post_merge_steps: recipe "onboard": max_args must be 0 to 16`},
		{"max_args 17", func(c *Config) { recipe(c, func(r *Recipe) { r.MaxArgs = 17 }) },
			`post_merge_steps: recipe "onboard": max_args must be 0 to 16`},
		{"max_args 16", func(c *Config) { recipe(c, func(r *Recipe) { r.MaxArgs = 16 }) }, ""},
		{"no projects", func(c *Config) { recipe(c, func(r *Recipe) { r.Projects = nil }) },
			`post_merge_steps: recipe "onboard": projects is required`},
		{"unknown project", func(c *Config) { recipe(c, func(r *Recipe) { r.Projects = []string{"nope"} }) },
			`post_merge_steps: recipe "onboard": project "nope" is not a configured project`},
		{"no profile", func(c *Config) {
			delete(c.Profiles, stepProfile)
			recipe(c, func(r *Recipe) { r.Profile = "" })
		},
			`post_merge_steps: recipe "onboard": profile is required`},
		{"unknown profile", func(c *Config) {
			delete(c.Profiles, stepProfile)
			recipe(c, func(r *Recipe) { r.Profile = "nope" })
		},
			`post_merge_steps: recipe "onboard": profile "nope" is not a profile`},
		{"no service account", func(c *Config) {
			c.Profiles[stepProfile] = Profile{Capabilities: []Capability{PostMergeStep, "github-write"}}
		}, `post_merge_steps: recipe "onboard": profile "steps-onboard" names no service_account`},
		{"lacks the capability", func(c *Config) {
			delete(c.Profiles, stepProfile)
			recipe(c, func(r *Recipe) { r.Profile = ProfileImageBuild })
		},
			`post_merge_steps: recipe "onboard": profile "image-build-submitter" does not grant post-merge-step`},
		{"review profile", func(c *Config) { c.ReviewProfile = stepProfile },
			`post_merge_steps: recipe "onboard": profile "steps-onboard" is review_profile`},
		{"ops profile", func(c *Config) { c.OpsProfile = stepProfile },
			`post_merge_steps: recipe "onboard": profile "steps-onboard" is the ops profile`},
		{"project profile", func(c *Config) {
			c.Projects[projectIdx(c, "dotfiles")].Profiles[ModeImplement] = stepProfile
		}, `post_merge_steps: recipe "onboard": profile "steps-onboard" is project dotfiles's implement profile`},
		{"project allowed", func(c *Config) {
			c.Projects[projectIdx(c, "dotfiles")].Allowed = map[Mode][]string{ModeReview: {stepProfile}}
		}, `post_merge_steps: recipe "onboard": profile "steps-onboard" is allowed to project dotfiles's review runs`},
		{"read-only step profile", func(c *Config) {
			c.Profiles[stepProfile] = Profile{ServiceAccount: stepSA, ReadOnly: true, Capabilities: []Capability{PostMergeStep}}
		}, `post_merge_steps: recipe "onboard": conflicting-profile: profile "steps-onboard" is read-only but grants post-merge-step`},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			c := stepConfig()
			x.edit(&c)
			err := c.ValidatePostMergeSteps()
			switch {
			case x.want == "" && err != nil:
				t.Errorf("error %v, want none", err)
			case x.want != "" && (err == nil || err.Error() != x.want):
				t.Errorf("error %v, want %q", err, x.want)
			}
		})
	}
}

func TestCheckSteps(t *testing.T) {
	s := stepConfig().PostMergeSteps
	s.Recipes = append(s.Recipes, Recipe{Name: "other", Profile: stepProfile, Projects: []string{"sillage"}, MaxArgs: 1})
	tooMany := make([]Step, MaxSteps+1)
	for i := range tooMany {
		tooMany[i] = Step{Recipe: stepRecipe}
	}
	just := func(args ...string) []Step { return []Step{{Recipe: stepRecipe, Args: args}} }
	cases := []struct {
		name   string
		steps  []Step
		argoCD bool
		want   string
	}{
		{"none", nil, false, ""},
		{"max steps", tooMany[:MaxSteps], false, ""},
		{"too many steps", tooMany, false, "at most 20 steps"},
		{"valid", []Step{{Recipe: stepRecipe, Args: []string{"env=prod", "k=v"}}}, false, ""},
		{"not allowlisted", []Step{{Recipe: stepRecipe}, {Recipe: "rm"}}, false,
			`step 2: recipe "rm" is not allowlisted for project vigie: a step that cannot run in-cluster stays a local step for the owner`},
		{"allowlisted for another project", []Step{{Recipe: "other"}}, false,
			`step 1: recipe "other" is not allowlisted for project vigie: a step that cannot run in-cluster stays a local step for the owner`},
		{"too many args", just("a", "b", "c"), false, `step 1: recipe "onboard" takes at most 2 arguments`},
		{"space", just("a b"), false,
			`step 1: argument "a b": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"leading dash", just("-x"), false,
			`step 1: argument "-x": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"quote", just(`a"b`), false,
			`step 1: argument "a\"b": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"empty arg", just(""), false,
			`step 1: argument "": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"201 chars", just(strings.Repeat("a", 201)), false,
			`step 1: argument "` + strings.Repeat("a", 201) + `": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"200 chars", just(strings.Repeat("a", 200)), false, ""},
		{"argocd off", []Step{{Recipe: stepRecipe, AfterApp: "app"}}, false,
			"step 1: after_argocd_app: Gordon does not read ArgoCD here"},
		{"bad app", []Step{{Recipe: stepRecipe, AfterApp: "App_1"}}, true,
			`step 1: after_argocd_app "App_1" is not an ArgoCD Application name`},
		{"app too long", []Step{{Recipe: stepRecipe, AfterApp: strings.Repeat("a", 254)}}, true,
			`step 1: after_argocd_app "` + strings.Repeat("a", 254) + `" is not an ArgoCD Application name`},
		{"valid app", []Step{{Recipe: stepRecipe, AfterApp: "my-app.v2"}}, true, ""},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			err := s.CheckSteps(stepProject, x.steps, x.argoCD)
			switch {
			case x.want == "" && err != nil:
				t.Errorf("error %v, want none", err)
			case x.want != "" && (err == nil || err.Error() != x.want):
				t.Errorf("error %v, want %q", err, x.want)
			}
		})
	}
}

func TestResolveStep(t *testing.T) {
	c := stepConfig()
	got, err := c.ResolveStep(Step{Recipe: stepRecipe}, stepProject)
	if err != nil {
		t.Fatal(err)
	}
	want := Resolved{ConfigVersion: stepMerge, Agent: "just-runner", Image: "example/steps:1", CredentialType: "none",
		Mode: ModeModelFree, Profile: stepProfile, ServiceAccount: stepSA, Workspace: stepProject,
		Capabilities: []Capability{PostMergeStep, "github-write"}}
	if got.Variant != "" || got.Model != "" || got.Effort != "" || got.ReadOnly ||
		got.Agent != want.Agent || got.Image != want.Image || got.CredentialType != want.CredentialType ||
		got.Mode != want.Mode || got.Profile != want.Profile || got.ServiceAccount != want.ServiceAccount ||
		got.Workspace != want.Workspace || got.ConfigVersion != want.ConfigVersion ||
		!slices.Equal(got.Capabilities, want.Capabilities) {
		t.Errorf("resolved %+v, want %+v", got, want)
	}

	// The project's Workspace, not its name, when they differ.
	c.PostMergeSteps.Recipes[0].Projects = []string{"portal"}
	if got, err := c.ResolveStep(Step{Recipe: stepRecipe}, "portal"); err != nil || got.Workspace != "hollingsworth" {
		t.Errorf("portal workspace %q (%v), want hollingsworth", got.Workspace, err)
	}
}

func TestResolveStepRefusals(t *testing.T) {
	c := stepConfig()
	c.PostMergeSteps.Recipes[0].Projects = []string{stepProject, "ghost"}
	type refusal struct {
		step          Step
		project, want string
		c             Config
	}
	cases := map[string]refusal{
		"unknown recipe":      {Step{Recipe: "nope"}, stepProject, CodeUnknownRecipe, c},
		"not for the project": {Step{Recipe: stepRecipe}, "sillage", CodeUnknownRecipe, c},
		"unknown project":     {Step{Recipe: stepRecipe}, "ghost", CodeUnknownProject, c},
		"too many args":       {Step{Recipe: stepRecipe, Args: []string{"a", "b", "c"}}, stepProject, CodeStepArgs, c},
	}
	bad := stepConfig()
	bad.Profiles[stepProfile] = Profile{Capabilities: []Capability{PostMergeStep, "github-write"}}
	cases["bad profile"] = refusal{Step{Recipe: stepRecipe}, stepProject, CodeUnknownProfile, bad}
	// Rules tightened after the declaration refuse its arguments at
	// dispatch.
	tightened := stepConfig()
	tightened.PostMergeSteps.Recipes[0].Args = []ArgRule{{Enum: []string{"plan"}}}
	cases["rule tightened"] = refusal{Step{Recipe: stepRecipe, Args: []string{"apply"}}, stepProject, CodeStepArgs,
		tightened}
	for name, x := range cases {
		_, err := x.c.ResolveStep(x.step, x.project)
		if got := code(err); got != x.want {
			t.Errorf("%s: code %q (%v), want %q", name, got, err, x.want)
		}
	}
}

func TestResolveRefusesStepProfileForAgentRun(t *testing.T) {
	c := stepConfig()
	for i := range c.Projects {
		if c.Projects[i].Name == stepProject {
			c.Projects[i].Profiles[ModeImplement] = stepProfile
		}
	}
	_, err := c.Resolve(Request{Project: stepProject, Variant: defaultVariant, Mode: ModeImplement})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeStepOnly {
		t.Fatalf("error %v, want code %s", err, CodeStepOnly)
	}
}
