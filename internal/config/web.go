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
	// Projects are the routing configuration's project names, read with
	// Owner: the projects the API's createTask may name.
	Projects []string
	// ParallelProjects are the names of those whose chains run their
	// subtasks in parallel (profile.Project.ParallelSubtasks), which the
	// API's task graph says.
	ParallelProjects []string
	// FanOutProjects are the names of those with at least two ask
	// Sessions (profile.Project.FanOut): the API's sendMessage refuses a
	// fan-out on a task of any other.
	FanOutProjects []string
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
		r.webRouting(&c)
	}
	return c, r.err()
}

// minFanOutSessions is the fewest ask Sessions a fan-out project has.
const minFanOutSessions = 2

// webRouting reads the API's owner, project names, parallel and fan-out
// project names from the routing configuration, required with the
// database: without it the API would answer nobody.
func (r *reader) webRouting(c *Web) {
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE is required with GORDON_DATABASE_URL_FILE: the API answers its policy.vikunja_owner only")
		return
	}
	routing := profile.Defaults()
	if !r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing) {
		return
	}
	if routing.Policy.VikunjaOwner == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE: policy.vikunja_owner is empty: the API would answer nobody")
	}
	c.Owner, c.Projects = routing.Policy.VikunjaOwner, make([]string, 0, len(routing.Projects))
	for _, p := range routing.Projects {
		c.Projects = append(c.Projects, p.Name)
		if p.ParallelSubtasks {
			c.ParallelProjects = append(c.ParallelProjects, p.Name)
		}
		if len(p.FanOut()) >= minFanOutSessions {
			c.FanOutProjects = append(c.FanOutProjects, p.Name)
		}
	}
}
