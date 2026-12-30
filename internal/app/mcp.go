package app

import (
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/inject"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/session"
	"github.com/sperano/gordon/internal/store"
)

// ServerMCP names the agent MCP server's listener.
const ServerMCP = "mcp"

// mcpKeyring is the task token keyring of the configured key; nil when
// none is configured.
func mcpKeyring(cfg config.Worker) (*mcp.Keyring, error) {
	if cfg.MCP.Key == nil {
		return nil, nil
	}
	return mcp.NewKeyring(cfg.MCP.Key)
}

// startMCP serves the agent listener when it is configured: the agent
// MCP server, the session store and, with messages (nil without Kelos),
// the live run's message route, all authenticated by the task token. It runs in the worker, which holds what the tools read: the
// task rows, descriptions, transcript and attachments (the worker role
// reads them).
func startMCP(g *group, log *slog.Logger, cfg config.Worker, reads mcp.Reads, sessions session.Store,
	messages inject.Source, keys *mcp.Keyring, m *metrics.Metrics, onListen OnListen) error {
	if cfg.MCP.ListenAddr == "" || keys == nil {
		return nil
	}
	h := agentHandler(log, reads, sessions, askSessions(cfg), messages, keys, m)
	return start(g, log, ServerMCP, cfg.MCP.ListenAddr, mcpServer(h), cfg.ShutdownGrace, onListen)
}

// askSessions are each configured project's ask Session names (its ask
// session and fan-out sessions), which the session store's ask-token
// route answers a project's Session credential for.
func askSessions(cfg config.Worker) session.ProjectSessions {
	return func(project string) []string {
		p, ok := cfg.Routing.ProjectNamed(project)
		if !ok {
			return nil
		}
		var names []string
		for _, s := range p.FanOut() {
			names = append(names, s.Name)
		}
		return names
	}
}

// agentHandler routes the agent listener: mcp.Path to the MCP server,
// session.Prefix to the session store (its ask-token route reading each
// project's ask Sessions from projects), inject.Path to messages unless
// it is nil, every other path 404.
func agentHandler(log *slog.Logger, reads mcp.Reads, sessions session.Store, projects session.ProjectSessions,
	messages inject.Source, keys *mcp.Keyring, m *metrics.Metrics) http.Handler {
	observe := func(tool, result string) {
		m.MCPCalls.WithLabelValues(metrics.Bound(tool, mcp.Tools), metrics.Bound(result, mcp.Results)).Inc()
	}
	mux := http.NewServeMux()
	mux.Handle(mcp.Path, mcp.New(keys, reads, apiv2.BuildVersion(), observe, log).Handler())
	observeSession := func(op, result string) {
		m.SessionRequests.WithLabelValues(metrics.Bound(op, session.Ops), metrics.Bound(result, session.Results)).Inc()
	}
	session.New(keys, sessions, projects, observeSession, log).Register(mux)
	if messages != nil {
		observeMessages := func(result string) {
			m.MessageRequests.WithLabelValues(metrics.Bound(result, inject.Results)).Inc()
		}
		inject.New(keys, messages, observeMessages, log).Register(mux)
	}
	return mux
}

// mcpServer bounds the MCP listener like the admin one, but lets a
// request write for its whole call timeout and then some: an attachment
// read can take most of it.
func mcpServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout, MaxHeaderBytes: maxHeaderBytes,
		ReadTimeout: adminReadTimeout, WriteTimeout: mcp.CallTimeout + writeSlack, IdleTimeout: idleTimeout}
}

// messageSource is the live runs' message deliverer, nil without Kelos:
// a delivery checks the Tasks under the admission lock.
func messageSource(s *store.Store, k *kelos.Client) inject.Source {
	if k == nil {
		return nil
	}
	return &inject.Deliverer{Store: s, Kelos: k}
}
