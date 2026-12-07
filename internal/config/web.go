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
		c.Owner, c.Projects, c.ParallelProjects = r.webRouting()
	}
	return c, r.err()
}

// webRouting reads the API's owner, project names and parallel project
// names from the routing configuration, required with the database:
// without it the API would answer nobody.
func (r *reader) webRouting() (string, []string, []string) {
	if r.str("GORDON_ROUTING_CONFIG_FILE", "") == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE is required with GORDON_DATABASE_URL_FILE: the API answers its policy.vikunja_owner only")
		return "", nil, nil
	}
	routing := profile.Defaults()
	if !r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &routing) {
		return "", nil, nil
	}
	if routing.Policy.VikunjaOwner == "" {
		r.fail("GORDON_ROUTING_CONFIG_FILE: policy.vikunja_owner is empty: the API would answer nobody")
	}
	projects := make([]string, 0, len(routing.Projects))
	var parallel []string
	for _, p := range routing.Projects {
		projects = append(projects, p.Name)
		if p.ParallelSubtasks {
			parallel = append(parallel, p.Name)
		}
	}
	return routing.Policy.VikunjaOwner, projects, parallel
}
