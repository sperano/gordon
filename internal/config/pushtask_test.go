package config

import (
	"strings"
	"testing"
)

// TestWorkerPushTasks: the routing file's push_tasks load, and a rule
// that could not create its task stops the worker.
func TestWorkerPushTasks(t *testing.T) {
	env := workerEnv(t)
	rule := `{"name":"agentshared","repository":"sperano/hollingsworth","branch":"main",` +
		`"paths":["helm/kelos/agentshared/**"],"project_id":1,"title":"Sync {short_sha}",` +
		`"description":"<p>Sync.</p>","labels":["auto-merge"],"agent":"claude-opus"}`
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"push_tasks":[`+rule+`]}`)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Routing.PushTasks; len(got) != 1 || got[0].Name != "agentshared" || got[0].ProjectID != 1 ||
		got[0].Labels[0] != "auto-merge" || got[0].Agent != "claude-opus" {
		t.Fatalf("push tasks %+v", got)
	}
	bad := strings.Replace(rule, `"project_id":1`, `"project_id":999`, 1)
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"push_tasks":[`+bad+`]}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: push_tasks: agentshared: project_id 999 is not a configured project") {
		t.Fatalf("unconfigured project: %v", err)
	}
}
