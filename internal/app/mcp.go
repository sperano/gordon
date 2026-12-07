package app

import (
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/session"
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
// MCP server and the session store, both authenticated by the task
// token. It runs in the worker, which holds what the tools read: the
// task rows and transcript (the worker role reads them) and the Vikunja
// reader for descriptions and attachments.
func startMCP(g *group, log *slog.Logger, cfg config.Worker, reads mcp.Reads, sessions session.Store,
	keys *mcp.Keyring, m *metrics.Metrics, onListen OnListen) error {
	if cfg.MCP.ListenAddr == "" || keys == nil {
		return nil
	}
	h := agentHandler(log, reads, sessions, keys, m)
	return start(g, log, ServerMCP, cfg.MCP.ListenAddr, mcpServer(h), cfg.ShutdownGrace, onListen)
}

// agentHandler routes the agent listener: mcp.Path to the MCP server,
// session.Prefix to the session store, every other path 404.
func agentHandler(log *slog.Logger, reads mcp.Reads, sessions session.Store, keys *mcp.Keyring,
	m *metrics.Metrics) http.Handler {
	observe := func(tool, result string) {
		m.MCPCalls.WithLabelValues(metrics.Bound(tool, mcp.Tools), metrics.Bound(result, mcp.Results)).Inc()
	}
	mux := http.NewServeMux()
	mux.Handle(mcp.Path, mcp.New(keys, reads, apiv2.BuildVersion(), observe, log).Handler())
	observeSession := func(op, result string) {
		m.SessionRequests.WithLabelValues(metrics.Bound(op, session.Ops), metrics.Bound(result, session.Results)).Inc()
	}
	session.New(keys, sessions, observeSession, log).Register(mux)
	return mux
}

// mcpServer bounds the MCP listener like the admin one, but lets a
// request write for its whole call timeout and then some: an attachment
// read can take most of it.
func mcpServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout, MaxHeaderBytes: maxHeaderBytes,
		ReadTimeout: adminReadTimeout, WriteTimeout: mcp.CallTimeout + writeSlack, IdleTimeout: idleTimeout}
}
