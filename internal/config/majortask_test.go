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
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true},"renovate_major_tasks":[]}`)
	if c, err = LoadWorker(envOf(env)); err != nil || len(c.Routing.MajorTasks) != 0 {
		t.Fatalf("emptied major tasks %+v, %v", c.Routing.MajorTasks, err)
	}
	rule := `{"repository":"sperano/vigie","project_id":103,"author":"renovate[bot]","label":"major"}`
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true},"renovate_major_tasks":[`+rule+`]}`)
	if c, err = LoadWorker(envOf(env)); err != nil || len(c.Routing.MajorTasks) != 1 || c.Routing.MajorTasks[0].ProjectID != 103 {
		t.Fatalf("replaced major tasks %+v, %v", c.Routing.MajorTasks, err)
	}
	bad := strings.Replace(rule, `"project_id":103`, `"project_id":999`, 1)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true},"renovate_major_tasks":[`+bad+`]}`)
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(),
		"GORDON_ROUTING_CONFIG_FILE: renovate_major_tasks: sperano/vigie: project_id 999 is not a configured project") {
		t.Fatalf("unconfigured project: %v", err)
	}
}

// TestWorkerMajorTaskRuleDecodedAlone: a rule's omitted keys stay empty
// instead of keeping the default rule's, its author and label are
// trimmed, and an unknown key in it is refused.
func TestWorkerMajorTaskRuleDecodedAlone(t *testing.T) {
	env := workerEnv(t)
	load := func(rule string) (Worker, error) {
		env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, `{"policy":{"pr_readiness":true}}`,
			map[string]string{"renovate_major_tasks": `[` + rule + `]`})
		return LoadWorker(envOf(env))
	}
	_, err := load(`{"project_id":103,"author":"renovate[bot]"}`)
	if err == nil || !strings.Contains(err.Error(), "renovate_major_tasks: : repository is not owner/name") {
		t.Fatalf("omitted repository: %v", err)
	}
	_, err = load(`{"repository":"sperano/vigie","project_id":103,"author":"renovate[bot]"}`)
	if err == nil || !strings.Contains(err.Error(), "renovate_major_tasks: sperano/vigie: label is required") {
		t.Fatalf("omitted label: %v", err)
	}
	_, err = load(`{"repository":"sperano/vigie","project_id":103,"author":"  ","label":"major"}`)
	if err == nil || !strings.Contains(err.Error(), "renovate_major_tasks: sperano/vigie: author is required") {
		t.Fatalf("blank author: %v", err)
	}
	c, err := load(`{"repository":"sperano/vigie","project_id":103,"author":" renovate[bot] ","label":"major\t"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Routing.MajorTasks[0]; got.Author != "renovate[bot]" || got.Label != "major" {
		t.Fatalf("rule %+v, want trimmed author and label", got)
	}
	_, err = load(`{"repository":"sperano/vigie","project_id":103,"author":"renovate[bot]","label":"major","x":1}`)
	if err == nil || !strings.Contains(err.Error(), `unknown field "x"`) {
		t.Fatalf("unknown key: %v", err)
	}
}
