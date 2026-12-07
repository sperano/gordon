package config

import (
	"strings"
	"testing"
	"time"
)

func TestMCPOffByDefault(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if c.MCP.ListenAddr != "" || c.MCP.Key != nil || c.MCP.SessionRetention != 30*24*time.Hour ||
		!strings.HasSuffix(c.String(), " mcp=off mcp_signing=false session_retention=720h0m0s") {
		t.Fatalf("MCP %+v, start log %q", c.MCP, c.String())
	}
}

func TestMCPLoads(t *testing.T) {
	env := workerEnv(t)
	key := strings.Repeat("s", 40)
	env["GORDON_MCP_LISTEN_ADDR"] = ":8082"
	env["GORDON_MCP_KEY_FILE"] = file(t, "mcp-key", key+"\n")
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.MCP.ListenAddr != ":8082" || string(c.MCP.Key) != key {
		t.Fatalf("MCP %+v", c.MCP)
	}
	if s := c.String(); !strings.HasSuffix(s, " mcp=:8082 mcp_signing=true session_retention=720h0m0s") ||
		strings.Contains(s, key) {
		t.Fatalf("start log %q", s)
	}
}

func TestMCPKeyAloneMintsWithoutListening(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_MCP_KEY_FILE"] = file(t, "mcp-key", strings.Repeat("s", 32))
	c, err := LoadWorker(envOf(env))
	if err != nil || c.MCP.ListenAddr != "" || len(c.MCP.Key) != 32 {
		t.Fatalf("MCP %+v, %v", c.MCP, err)
	}
}

func TestSessionRetentionLoads(t *testing.T) {
	env := workerEnv(t)
	env["GORDON_SESSION_RETENTION"] = "72h"
	c, err := LoadWorker(envOf(env))
	if err != nil || c.MCP.SessionRetention != 72*time.Hour {
		t.Fatalf("MCP %+v, %v", c.MCP, err)
	}
}

func TestMCPRefusals(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"listener without key": {map[string]string{"GORDON_MCP_LISTEN_ADDR": ":8082"},
			"GORDON_MCP_LISTEN_ADDR needs GORDON_MCP_KEY_FILE"},
		"short key": {map[string]string{"GORDON_MCP_KEY_FILE": "short"}, "GORDON_MCP_KEY_FILE: want at least 32 bytes"},
		"empty key": {map[string]string{"GORDON_MCP_KEY_FILE": "empty"}, "is empty"},
		"missing key": {map[string]string{"GORDON_MCP_KEY_FILE": "/nonexistent/mcp-key"},
			"GORDON_MCP_KEY_FILE: open /nonexistent/mcp-key"},
		"zero session retention": {map[string]string{"GORDON_SESSION_RETENTION": "0s"},
			`GORDON_SESSION_RETENTION="0s": want a positive duration`},
	}
	for name, c := range cases {
		env := workerEnv(t)
		for k, v := range c.env {
			switch v {
			case "short":
				v = file(t, "short-key", strings.Repeat("s", 31))
			case "empty":
				v = file(t, "empty-key", "\n")
			}
			env[k] = v
		}
		_, err := LoadWorker(envOf(env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}
