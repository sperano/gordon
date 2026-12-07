package graph

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/onboard"
)

// ErrOnboardingOff refuses an onboardProject while the web mode names no
// onboarding project.
var ErrOnboardingOff = errors.New("the new-project form is off: the web mode names no onboarding project")

// newProjectOptions are what the new-project form offers.
func (r *Resolver) newProjectOptions() *NewProjectOptions {
	return &NewProjectOptions{Project: optional(r.OnboardProject), Owner: r.Routing.Policy.GitHubOwner,
		Visibilities: onboard.Visibilities, Licenses: onboard.Licenses,
		AgentConfigs: onboard.KnownAgentConfigs(r.Routing), Parents: r.projectNames()}
}

// answers are the form's input as the onboarding answers.
func answers(in NewProjectInput) onboard.Answers {
	return onboard.Answers{Name: in.Name, Existing: isTrue(in.Existing), Visibility: deref(in.Visibility),
		License: deref(in.License), Description: deref(in.Description), Title: deref(in.Title),
		Parent: deref(in.Parent), AgentConfigs: in.AgentConfigs, CIChecks: in.CiChecks}
}

// onboardProject stores the create-task of the task that onboards the
// repository in answers, in the onboarding project, once the answers are
// valid: a task in do mode with the project's default agent, started
// once created unless start is false. It goes through createTask, so the
// worker creates it as any task of the web app.
func (r *Resolver) onboardProject(ctx context.Context, key string, in NewProjectInput, start *bool) (*CreateTaskReceipt, error) {
	if r.OnboardProject == "" {
		return nil, ErrOnboardingOff
	}
	a := answers(in)
	if err := onboard.Validate(r.Routing, a); err != nil {
		return nil, err
	}
	description := onboard.Description(r.Routing, a)
	mode, send := TaskModeDo, start == nil || *start
	return r.createTask(ctx, r.OnboardProject, key, onboard.Title(r.Routing, a), &description,
		&NewTaskFields{Mode: &mode, Send: &send})
}
