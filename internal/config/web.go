package config

import (
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/profile"
)

// Web is the web mode's configuration. It serves the embedded app and,
// with a database URL, the app's API (internal/webapi), which answers
// only Owner.
type Web struct {
	ListenAddr    string
	AdminAddr     string
	LogLevel      slog.Level
	ShutdownGrace time.Duration
	// DatabaseURL is the web role's, "" while the API is off.
	DatabaseURL string
	// Owner is the routing configuration's policy.vikunja_owner, read
	// only with DatabaseURL: the one user the API answers.
	Owner string
	// Routing is the routing configuration, read with Owner: the
	// projects the API's createTask may name, and the agents, efforts and
	// ask lanes a new task's fields are checked against.
	Routing profile.Config
	// OnboardProject is the routing project whose agents onboard a
	// repository (the deployment's own): the new-project form creates
	// its onboarding task there. "" turns the form off.
	OnboardProject string
}

// LoadWeb reads the web mode's configuration.
func LoadWeb(env Getenv) (Web, error) {
	r := &reader{env: env}
	c := Web{ListenAddr: r.str("GORDON_LISTEN_ADDR", DefaultListenAddr),
		AdminAddr:     r.str("GORDON_ADMIN_ADDR", DefaultAdminAddr),
		LogLevel:      r.logLevel(),
		ShutdownGrace: r.duration("GORDON_SHUTDOWN_GRACE", DefaultShutdownGrace),
		DatabaseURL:   r.secretFile("GORDON_DATABASE_URL_FILE")}
	if c.DatabaseURL != "" {
		before := len(r.errs)
		c.Owner, c.Routing = r.webRouting()
		c.OnboardProject = r.onboardProject(c.Routing, len(r.errs) == before)
	}
	return c, r.err()
}

// onboardProject reads GORDON_ONBOARD_PROJECT, which must name a project
// of the routing configuration: a form whose task would be created
// nowhere is a misconfiguration, not a form turned off.
func (r *reader) onboardProject(routing profile.Config, loaded bool) string {
	name := r.str("GORDON_ONBOARD_PROJECT", "")
	// A routing file that did not load has its own error; one that
	// loaded with no project still cannot hold the form's.
	if name == "" || !loaded {
		return name
	}
	if _, ok := routing.ProjectNamed(name); !ok {
		r.fail("GORDON_ONBOARD_PROJECT: project %q is not in GORDON_ROUTING_CONFIG_FILE", name)
		return ""
	}
	return name
}

// webRouting reads the API's owner and the routing configuration,
// required with the database: without it the API would answer nobody.
func (r *reader) webRouting() (string, profile.Config) {
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE is required with GORDON_DATABASE_URL_FILE: the API answers its policy.vikunja_owner only")
		return "", profile.Config{}
	}
	routing := profile.Defaults()
	if !r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing) {
		return "", profile.Config{}
	}
	if routing.Policy.VikunjaOwner == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE: policy.vikunja_owner is empty: the API would answer nobody")
	}
	return routing.Policy.VikunjaOwner, routing
}
