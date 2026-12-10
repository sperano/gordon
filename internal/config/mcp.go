package config

import (
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/mcp"
)

// MCP is the worker's agent MCP server configuration (internal/mcp).
type MCP struct {
	// ListenAddr is the MCP endpoint's listener; "" serves none.
	ListenAddr string
	// Key signs the agents' task tokens: Task templates get each run's
	// token as mcp_token, and the endpoint verifies them. nil mints none.
	// Read once at start: a rotated key applies on the next rollout.
	Key []byte
	// SessionRetention is how long an agent session file is kept after
	// its last upload (GORDON_SESSION_RETENTION, positive).
	SessionRetention time.Duration
}

// DefaultSessionRetention keeps a session file a month after its last
// upload, like a run's events.
const DefaultSessionRetention = 30 * 24 * time.Hour

// mcp reads GORDON_MCP_LISTEN_ADDR and GORDON_MCP_KEY_FILE. The key may
// be set alone (Tasks get tokens before the endpoint is exposed); the
// listener needs the key.
func (r *reader) mcp() MCP {
	c := MCP{ListenAddr: r.str("GORDON_MCP_LISTEN_ADDR", ""),
		SessionRetention: r.duration("GORDON_SESSION_RETENTION", DefaultSessionRetention)}
	if key := r.secretFile("GORDON_MCP_KEY_FILE"); key != "" {
		if len(key) < mcp.MinKeyBytes {
			r.fail("GORDON_MCP_KEY_FILE: want at least %d bytes", mcp.MinKeyBytes)
		} else {
			c.Key = []byte(key)
		}
	}
	if c.ListenAddr != "" && r.str("GORDON_MCP_KEY_FILE", "") == "" {
		r.fail("GORDON_MCP_LISTEN_ADDR needs GORDON_MCP_KEY_FILE")
	}
	return c
}

// String names the settings without the key, for the start log.
func (c MCP) String() string {
	addr := c.ListenAddr
	if addr == "" {
		addr = "off"
	}
	return fmt.Sprintf("mcp=%s mcp_signing=%v session_retention=%s", addr, c.Key != nil, c.SessionRetention)
}

// LoadMCPKey reads the MCP signing key alone (GORDON_MCP_KEY_FILE,
// required), for minting an identity token.
func LoadMCPKey(env Getenv) ([]byte, error) {
	r := &reader{env: env}
	key := r.requiredSecret("GORDON_MCP_KEY_FILE")
	if key != "" && len(key) < mcp.MinKeyBytes {
		r.fail("GORDON_MCP_KEY_FILE: want at least %d bytes", mcp.MinKeyBytes)
	}
	if err := r.err(); err != nil {
		return nil, err
	}
	return []byte(key), nil
}
