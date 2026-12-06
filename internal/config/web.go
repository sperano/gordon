package config

import (
	"log/slog"
	"time"
)

// Web is the web mode's configuration. It serves the embedded app and
// holds no database URL, token or key yet.
type Web struct {
	ListenAddr    string
	AdminAddr     string
	LogLevel      slog.Level
	ShutdownGrace time.Duration
}

// LoadWeb reads the web mode's configuration.
func LoadWeb(env Getenv) (Web, error) {
	r := &reader{env: env}
	c := Web{ListenAddr: r.str("GORDON_LISTEN_ADDR", DefaultListenAddr),
		AdminAddr:     r.str("GORDON_ADMIN_ADDR", DefaultAdminAddr),
		LogLevel:      r.logLevel(),
		ShutdownGrace: r.duration("GORDON_SHUTDOWN_GRACE", DefaultShutdownGrace)}
	return c, r.err()
}
