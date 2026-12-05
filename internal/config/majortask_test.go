package config

import (
	"strings"
	"testing"
)

// TestWorkerMajorTasks: the default opts Hollingsworth in, a routing
// file's empty list turns the tasks off, its own rule replaces the
// default, and a rule that could never create its tasks stops the worker.
func TestWorkerMajorTasks(t *testing.T) {
	env := workerEnv(t)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Routing.MajorTasks; len(got) != 1 || got[0].Repository != "sperano/hollingsworth" {
		t.Fatalf("default major tasks %+v", got)
	}
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"renovate_major_tasks":[]}`)
	if c, err = LoadWorker(envOf(env)); err != nil || len(c.Routing.MajorTasks) != 0 {
		t.Fatalf("emptied major tasks %+v, %v", c.Routing.MajorTasks, err)
	}
	rule := `{"repository":"sperano/vigie","project_id":103,"author":"renovate[bot]","label":"major"}`
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"renovate_major_tasks":[`+rule+`]}`)
	if c, err = LoadWorker(envOf(env)); err != nil || len(c.Routing.MajorTasks) != 1 || c.Routing.MajorTasks[0].ProjectID != 103 {
		t.Fatalf("replaced major tasks %+v, %v", c.Routing.MajorTasks, err)
	}
	bad := strings.Replace(rule, `"project_id":103`, `"project_id":999`, 1)
	env["GORDON_ROUTING_CONFIG_FILE"] = file(t, "routing.json", `{"policy":{"pr_readiness":true},"renovate_major_tasks":[`+bad+`]}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: renovate_major_tasks: sperano/vigie: project_id 999 is not a configured project") {
		t.Fatalf("unconfigured project: %v", err)
	}
}
