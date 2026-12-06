package app

import (
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/metrics"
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

// startMCP serves the agent MCP server when its listener is configured.
// It runs in the worker, which holds what its tools read: the task rows
// and transcript (the worker role reads them) and the Vikunja reader for
// descriptions and attachments.
func startMCP(g *group, log *slog.Logger, cfg config.Worker, reads mcp.Reads, keys *mcp.Keyring, m *metrics.Metrics,
	onListen OnListen) error {
	if cfg.MCP.ListenAddr == "" || keys == nil {
		return nil
	}
	observe := func(tool, result string) {
		m.MCPCalls.WithLabelValues(metrics.Bound(tool, mcp.Tools), metrics.Bound(result, mcp.Results)).Inc()
	}
	srv := mcp.New(keys, reads, apiv2.BuildVersion(), observe, log)
	return start(g, log, ServerMCP, cfg.MCP.ListenAddr, mcpServer(srv.Handler()), cfg.ShutdownGrace, onListen)
}

// mcpServer bounds the MCP listener like the admin one, but lets a
// request write for its whole call timeout and then some: an attachment
// read can take most of it.
func mcpServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout, MaxHeaderBytes: maxHeaderBytes,
		ReadTimeout: adminReadTimeout, WriteTimeout: mcp.CallTimeout + writeSlack, IdleTimeout: idleTimeout}
}
