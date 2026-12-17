package config

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
)

// TestWorkerAskSession: a project's ask session is read from the routing
// file (a profile keyed by the removed discuss mode is ignored), and one
// that names no Kubernetes object stops the worker.
func TestWorkerAskSession(t *testing.T) {
	env := workerEnv(t)
	project := `{"name":"gordon","vikunja_id":147,"workspace":"gordon","repository":"sperano/gordon",` +
		`"profiles":{"implement":"default","discuss":"discuss-default"},` +
		`"ask_session":{"name":"ask-gordon","variant":"claude-opus","turn_timeout_seconds":600}}`
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"renovate_major_tasks":[],"projects":[`+project+`]}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Routing.Project(147)
	want := profile.AskSession{Name: "ask-gordon", Variant: "claude-opus", TurnTimeoutSeconds: 600}
	if !ok || p.AskSession == nil || *p.AskSession != want {
		t.Fatalf("project %+v, %v", p.AskSession, ok)
	}
	bad := strings.Replace(project, `"name":"ask-gordon"`, `"name":"Ask_Gordon"`, 1)
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"renovate_major_tasks":[],"projects":[`+bad+`]}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		`GORDON_ROUTING_CONFIG_FILE: project gordon: ask_session name "Ask_Gordon" is not a Kubernetes object name`) {
		t.Fatalf("bad name: %v", err)
	}
}
