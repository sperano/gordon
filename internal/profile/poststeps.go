package profile

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// ModeModelFree is a run no agent works in (a post-merge step): its
// profile is its recipe's, never a project's.
const ModeModelFree Mode = "model-free"

// PostMergeSteps is the allowlist of the post-merge steps an agent may
// declare for its task (routing key post_merge_steps) and the runner
// that runs them. Each recipe is a recipe of its projects' repositories
// (a `just` recipe unless Command says otherwise), run on the merge
// commit by a model-free runner Task under the recipe's own execution
// profile. No recipe turns the steps off.
type PostMergeSteps struct {
	// Runner is the step runner's worker: type, image and credentials.
	Runner StepRunner `json:"runner"`
	// Recipes are the recipes a step may name.
	Recipes []Recipe `json:"recipes"`
	// Command is the words a step's command line starts with, before its
	// recipe and arguments (nil: DefaultStepCommand). Gordon renders the
	// line in notices and on the transcript and gives it to the runner's
	// template; the runner image runs it.
	Command []string `json:"command,omitempty"`
	// Limits lower the steps' built-in bounds (0: the bound itself).
	Limits StepLimits `json:"limits,omitzero"`
}

// StepRunner is the step runner's worker type, image and credential type
// (a model-free image: credentials none).
type StepRunner struct {
	Type           string `json:"type"`
	Image          string `json:"image"`
	CredentialType string `json:"credential_type"`
}

// Recipe is one allowlisted recipe.
type Recipe struct {
	// Name is the recipe, the word after Command.
	Name string `json:"name"`
	// Profile is the execution profile its runner Task runs as: only the
	// Secrets and roles this recipe needs.
	Profile string `json:"profile"`
	// Projects are the projects whose tasks may declare it.
	Projects []string `json:"projects"`
	// MinArgs and MaxArgs are how many arguments a step must and may
	// pass it (MaxArgs 0: none).
	MinArgs int `json:"min_args,omitempty"`
	MaxArgs int `json:"max_args,omitempty"`
	// Args are the rules of each argument by position, the first for the
	// first argument; an argument past them, or under a rule with neither
	// pattern nor enum, needs only the floor every argument meets.
	Args []ArgRule `json:"args,omitempty"`
	// RequiresGo is false for a recipe that runs without the owner's go
	// (nil: true; GoRequired).
	RequiresGo *bool `json:"requires_go,omitempty"`
}

// GoRequired reports whether a step of the recipe waits for the owner's
// go (requires_go, true unless set false).
func (r Recipe) GoRequired() bool { return r.RequiresGo == nil || *r.RequiresGo }

// DefaultStepCommand is a step's command without post_merge_steps.command.
var DefaultStepCommand = []string{"just"}

// maxCommandWords bounds post_merge_steps.command.
const maxCommandWords = 8

// maxRecipeName bounds a recipe name.
const maxRecipeName = 63

var (
	// recipeName is what a recipe name, the word after the command (a
	// `just` recipe under the default command), may hold: lower-case
	// letters, digits, _ and -, without a leading - or _.
	recipeName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	// stepArg is what a step argument may hold, whatever its recipe's
	// rules: no blank, quote, shell metacharacter or leading -, so it
	// reaches the recipe as one word and is never read as an option.
	stepArg = regexp.MustCompile(`^[A-Za-z0-9._:/=@+,][A-Za-z0-9._:/=@+,-]*$`)
	// argoCDApp is an ArgoCD Application name (a DNS-1123 subdomain
	// label set).
	argoCDApp = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	// commandWord is what a command word may hold: no blank.
	commandWord = regexp.MustCompile(`^\S+$`)
)

// maxArgoCDApp bounds an ArgoCD Application name.
const maxArgoCDApp = 253

// CommandWords is the words a step's command line starts with.
func (s PostMergeSteps) CommandWords() []string {
	if len(s.Command) == 0 {
		return slices.Clone(DefaultStepCommand)
	}
	return slices.Clone(s.Command)
}

// CommandLine is a step's command line, as words: CommandWords, its
// recipe, its arguments.
func (s PostMergeSteps) CommandLine(st Step) []string {
	return append(append(s.CommandWords(), st.Recipe), st.Args...)
}

// NeedsGo reports whether a step of the recipe waits for the owner's go:
// true for a recipe no longer allowlisted, which then cannot run anyway.
func (s PostMergeSteps) NeedsGo(recipe string) bool {
	r, ok := s.Recipe(recipe)
	return !ok || r.GoRequired()
}

// Enabled reports whether any recipe is allowlisted.
func (s PostMergeSteps) Enabled() bool { return len(s.Recipes) > 0 }

// Recipe returns the allowlisted recipe of a name.
func (s PostMergeSteps) Recipe(name string) (Recipe, bool) {
	for _, r := range s.Recipes {
		if r.Name == name {
			return r, true
		}
	}
	return Recipe{}, false
}

// Step is one declared post-merge step: a recipe, its arguments and the
// ArgoCD Application that must have synced the merge first ("" for none).
type Step struct {
	Recipe   string   `json:"recipe"`
	Args     []string `json:"args"`
	AfterApp string   `json:"after_argocd_app,omitempty"`
}

// CheckSteps refuses steps a project's task may not declare: more than
// the steps limit, a recipe not allowlisted for the project, arguments
// its recipe refuses (CheckArgs), an ArgoCD Application name that is
// malformed, and an ArgoCD condition while argoCD is false (Gordon
// cannot read ArgoCD).
func (s PostMergeSteps) CheckSteps(project string, steps []Step, argoCD bool) error {
	if max := s.Limits.Steps(); len(steps) > max {
		return fmt.Errorf("at most %d steps", max)
	}
	for i, st := range steps {
		if err := s.checkStep(project, st, argoCD); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return nil
}

func (s PostMergeSteps) checkStep(project string, st Step, argoCD bool) error {
	r, ok := s.Recipe(st.Recipe)
	if !ok || !slices.Contains(r.Projects, project) {
		return fmt.Errorf("recipe %q is not allowlisted for project %s: a step that cannot run in-cluster "+
			"stays a local step for the owner", st.Recipe, project)
	}
	if err := s.CheckArgs(r, st.Args); err != nil {
		return err
	}
	if st.AfterApp == "" {
		return nil
	}
	if !argoCD {
		return fmt.Errorf("after_argocd_app: Gordon does not read ArgoCD here")
	}
	if len(st.AfterApp) > maxArgoCDApp || !argoCDApp.MatchString(st.AfterApp) {
		return fmt.Errorf("after_argocd_app %q is not an ArgoCD Application name", st.AfterApp)
	}
	return nil
}

// ValidatePostMergeSteps refuses an allowlist that could run a recipe
// outside its contract: a runner without type, image or credential
// type; a malformed command or limit; a recipe name that is malformed or
// listed twice, with no project, an unknown project, or argument rules
// out of range or malformed (checkArgRules); a recipe
// profile that is unknown, read-only, runs as no ServiceAccount, does not
// grant post-merge-step, or is an ops target's, the review profile or a
// project's; and post-merge-step granted by any other profile. No recipe
// is valid (the steps are off) as long as no profile grants the
// capability.
func (c Config) ValidatePostMergeSteps() error {
	s := c.PostMergeSteps
	if err := c.checkStepCapability(); err != nil {
		return err
	}
	if !s.Enabled() {
		return nil
	}
	if s.Runner.Type == "" || s.Runner.Image == "" || s.Runner.CredentialType == "" {
		return fmt.Errorf("post_merge_steps: runner type, image and credential_type are required")
	}
	if err := s.checkCommand(); err != nil {
		return fmt.Errorf("post_merge_steps: %w", err)
	}
	if err := s.Limits.check(); err != nil {
		return fmt.Errorf("post_merge_steps: limits: %w", err)
	}
	seen := map[string]bool{}
	for _, r := range s.Recipes {
		if seen[r.Name] {
			return fmt.Errorf("post_merge_steps: recipe %q is listed twice", r.Name)
		}
		seen[r.Name] = true
		if err := c.checkRecipe(r); err != nil {
			return fmt.Errorf("post_merge_steps: recipe %q: %w", r.Name, err)
		}
	}
	return nil
}

func (c Config) checkRecipe(r Recipe) error {
	if len(r.Name) > maxRecipeName || !recipeName.MatchString(r.Name) {
		return fmt.Errorf("the name must be 1 to %d characters of [a-z0-9_-], starting with [a-z0-9]", maxRecipeName)
	}
	if err := c.PostMergeSteps.checkArgRules(r); err != nil {
		return err
	}
	if len(r.Projects) == 0 {
		return fmt.Errorf("projects is required")
	}
	for _, p := range r.Projects {
		if _, ok := c.projectByName(p); !ok {
			return fmt.Errorf("project %q is not a configured project", p)
		}
	}
	return c.checkStepProfile(r.Profile)
}

// checkStepProfile refuses a recipe profile that is not a step profile.
func (c Config) checkStepProfile(name string) error {
	prof, ok := c.Profiles[name]
	switch {
	case name == "":
		return fmt.Errorf("profile is required")
	case !ok:
		return fmt.Errorf("profile %q is not a profile", name)
	case prof.ServiceAccount == "":
		return fmt.Errorf("profile %q names no service_account", name)
	case !slices.Contains(prof.Capabilities, PostMergeStep):
		return fmt.Errorf("profile %q does not grant %s", name, PostMergeStep)
	case name == c.ReviewProfile:
		return fmt.Errorf("profile %q is review_profile", name)
	}
	for _, lm := range c.OpsModes() {
		if lm.Profile == name {
			return fmt.Errorf("profile %q is the %s profile", name, lm.Mode)
		}
	}
	if err := c.checkNotProjectProfile(name); err != nil {
		return err
	}
	return c.checkProfile(name, prof, ModeModelFree)
}

// checkNotProjectProfile refuses a profile a project names or allows for
// any mode: an agent run must never get a step's credentials.
func (c Config) checkNotProjectProfile(name string) error {
	for _, p := range c.Projects {
		for _, mode := range slices.Sorted(maps.Keys(p.Profiles)) {
			if p.Profiles[mode] == name {
				return fmt.Errorf("profile %q is project %s's %s profile", name, p.Name, mode)
			}
		}
		for _, mode := range slices.Sorted(maps.Keys(p.Allowed)) {
			if slices.Contains(p.Allowed[mode], name) {
				return fmt.Errorf("profile %q is allowed to project %s's %s runs", name, p.Name, mode)
			}
		}
	}
	return nil
}

// checkStepCapability refuses post-merge-step in a profile no recipe
// names.
func (c Config) checkStepCapability() error {
	for _, name := range slices.Sorted(maps.Keys(c.Profiles)) {
		if !slices.Contains(c.Profiles[name].Capabilities, PostMergeStep) {
			continue
		}
		if !slices.ContainsFunc(c.PostMergeSteps.Recipes, func(r Recipe) bool { return r.Profile == name }) {
			return fmt.Errorf("profile %q grants %s but no post_merge_steps recipe names it", name, PostMergeStep)
		}
	}
	return nil
}

// ResolveStep returns the profile of a step's runner Task in a project:
// the step runner's worker, the recipe's profile, the project's
// Workspace (the runner checks out the merge commit), mode model-free.
// No variant, model or effort: no agent runs. It refuses a recipe no
// longer allowlisted for the project and arguments its rules refuse now
// (CheckArgs), as they were checked at declaration.
func (c Config) ResolveStep(st Step, project string) (Resolved, error) {
	r, ok := c.PostMergeSteps.Recipe(st.Recipe)
	if !ok || !slices.Contains(r.Projects, project) {
		return Resolved{}, refuse(CodeUnknownRecipe, "recipe %q in %s", st.Recipe, project)
	}
	if err := c.PostMergeSteps.CheckArgs(r, st.Args); err != nil {
		return Resolved{}, refuse(CodeStepArgs, "%v", err)
	}
	proj, ok := c.projectByName(project)
	if !ok {
		return Resolved{}, refuse(CodeUnknownProject, "project %q", project)
	}
	if err := c.checkStepProfile(r.Profile); err != nil {
		return Resolved{}, refuse(CodeUnknownProfile, "%v", err)
	}
	prof, run := c.Profiles[r.Profile], c.PostMergeSteps.Runner
	return Resolved{
		ConfigVersion: c.Version, Agent: run.Type, Image: run.Image, CredentialType: run.CredentialType,
		Mode: ModeModelFree, Profile: r.Profile, ServiceAccount: prof.ServiceAccount, Workspace: proj.Workspace,
		Capabilities: slices.Clone(prof.Capabilities),
	}, nil
}
