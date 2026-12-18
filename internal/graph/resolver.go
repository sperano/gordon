package graph

import (
	"time"

	"github.com/sperano/gordon/internal/profile"
)

//go:generate go tool gqlgen generate

// Resolver answers the schema's queries from a Store and stores its
// mutations' commands there. Its query methods (schema.resolvers.go)
// call the readers in reads.go, but for projects, which adds the
// configured projects to Store.TaskProjects; its mutations call
// commands.go.
type Resolver struct {
	Store Store
	// Routing is the trusted routing configuration: the projects a
	// createTask may name, and the agents, efforts and ask lanes its
	// typed fields are checked against.
	Routing profile.Config
	// Owner is the one user the API answers, whom an edit of a project's
	// settings records as its editor.
	Owner string
	// OnboardProject is the configured project whose agents onboard a
	// repository (the deployment's): where onboardProject creates its
	// task. "" turns the new-project form off.
	OnboardProject string
	// TokensEnabled is whether the deployment serves the token listener:
	// without it, mintApiToken is refused (ErrTokensOff).
	TokensEnabled bool
	// Choices are the cores and memory choices newTaskOptions lists:
	// none while the deployment gives the web app no dispatch
	// configuration.
	Choices Choices
	// Usage reads an account's usage from its provider; nil answers
	// every account's usage null.
	Usage UsageReader
	// Pods reads the agents' namespace's pods; nil while the deployment
	// names none (status OFF).
	Pods PodReader
	// WebPushKey is the VAPID public key browsers subscribe with; ""
	// refuses subscribeWebPush (ErrWebPushOff).
	WebPushKey string
	// Now is the clock accountLimits assesses the limits against, and
	// the builds' read time; nil is time.Now.
	Now func() time.Time
	// BuildsTicker starts the builds subscription's ticks and returns
	// them with their stop; nil ticks every BuildsPollInterval.
	BuildsTicker func() (<-chan time.Time, func())
}

// now is r.Now's time, else the wall clock's.
func (r *Resolver) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}
