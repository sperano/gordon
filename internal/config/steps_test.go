package config

import (
	"strings"
	"testing"
)

// stepRouting allowlists one recipe, run under the step-deployer profile.
const stepRouting = `{"profiles":{"step-deployer":{"service_account":"kelos-step-deployer",` +
	`"capabilities":["github-readonly","post-merge-step"]}},` +
	`"post_merge_steps":{"runner":{"type":"claude-code","image":"runner:1","credential_type":"none"},` +
	`"recipes":[{"name":"deploy","profile":"step-deployer","projects":["hollingsworth"],"max_args":1}]},` +
	`"policy":{"pr_readiness":true}}`

// stepDispatch has the post-merge-steps template and the recipe's profile.
const stepDispatch = `{"version":"d-1","namespace":"kelos-agents",` +
	`"families":{"post-merge-steps":{"prompt":"run"}},"profiles":{"step-deployer":{"secrets":["deploy-key"]}}}`

func stepEnv(t *testing.T, dispatch string) map[string]string {
	env := workerEnv(t)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, stepRouting)
	env["GORDON_DISPATCH_CONFIG_FILE"] = file(t, "dispatch.json", dispatch)
	return env
}

func TestWorkerLoadsPostMergeSteps(t *testing.T) {
	c, err := LoadWorker(envOf(stepEnv(t, stepDispatch)))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Routing.PostMergeSteps.Enabled() {
		t.Fatalf("post_merge_steps not loaded: %+v", c.Routing.PostMergeSteps)
	}
}

func TestWorkerRefusesStepsTheDispatchCannotBuild(t *testing.T) {
	cases := map[string]struct{ dispatch, want string }{
		"no template": {`{"version":"d-1","namespace":"kelos-agents","profiles":{"step-deployer":{}}}`,
			"GORDON_DISPATCH_CONFIG_FILE: families has no post-merge-steps template, which post_merge_steps needs"},
		"no recipe profile": {`{"version":"d-1","namespace":"kelos-agents","families":{"post-merge-steps":{"prompt":"run"}}}`,
			`GORDON_DISPATCH_CONFIG_FILE: profiles has no "step-deployer", post_merge_steps recipe "deploy"'s profile`},
	}
	for name, c := range cases {
		_, err := LoadWorker(envOf(stepEnv(t, c.dispatch)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

func TestWorkerWithoutRecipesChecksNoSteps(t *testing.T) {
	if _, err := LoadWorker(envOf(workerEnv(t))); err != nil {
		t.Fatal(err)
	}
}

func TestArgoCDNamespace(t *testing.T) {
	env := workerEnv(t)
	c, err := LoadWorker(envOf(env))
	if err != nil || c.Kelos.ArgoCDNamespace != "" {
		t.Fatalf("default ArgoCDNamespace %q, %v", c.Kelos.ArgoCDNamespace, err)
	}
	env["GORDON_ARGOCD_NAMESPACE"] = "argocd"
	if c, err = LoadWorker(envOf(env)); err != nil || c.Kelos.ArgoCDNamespace != "argocd" {
		t.Fatalf("ArgoCDNamespace %q, %v", c.Kelos.ArgoCDNamespace, err)
	}
}

// TestWorkerLoadsTheStepPolicyKeys: the recipe's argument rules and go,
// the command, the limits and the capabilities map decode from the
// routing file.
func TestWorkerLoadsTheStepPolicyKeys(t *testing.T) {
	env := stepEnv(t, stepDispatch)
	overlay := strings.Replace(stepRouting, `"github-readonly","post-merge-step"`, `"aws-step-deploy","post-merge-step"`, 1)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, overlay, map[string]string{
		"capabilities": `{"aws-step-deploy":{"writes":true},"github-write":{"writes":true},` +
			`"github-readonly":{"writes":false},"cluster-read":{},"namespace-read":{},"image-build-submit":{"writes":true},` +
			`"postgres-test":{},"puckdb-prod-readonly":{},"mactest":{}}`,
		"post_merge_steps": `{"runner":{"type":"claude-code","image":"runner:1","credential_type":"none"},` +
			`"command":["make","-C","ops"],"limits":{"max_steps":5,"max_args":2,"max_arg_length":40,"max_log_bytes":1024},` +
			`"recipes":[{"name":"deploy","profile":"step-deployer","projects":["hollingsworth"],"min_args":1,"max_args":2,` +
			`"args":[{"enum":["plan","apply"]},{"pattern":"env=[a-z]+"}],"requires_go":false}]}`,
	})
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Routing.PostMergeSteps
	r, _ := s.Recipe("deploy")
	if r.GoRequired() || r.MinArgs != 1 || r.MaxArgs != 2 || len(r.Args) != 2 || r.Args[0].Enum[1] != "apply" ||
		r.Args[1].Pattern != "env=[a-z]+" || s.Limits.Steps() != 5 || s.Limits.LogBytes() != 1024 ||
		s.Limits.Args() != 2 || s.Limits.ArgLength() != 40 ||
		strings.Join(s.CommandWords(), " ") != "make -C ops" {
		t.Fatalf("post_merge_steps %+v", s)
	}
	if writing, known := c.Routing.Writes("aws-step-deploy"); !writing || !known {
		t.Errorf("aws-step-deploy writes %v known %v, want both", writing, known)
	}
}

func TestWorkerRefusesABuiltinCapabilityInTheMap(t *testing.T) {
	env := stepEnv(t, stepDispatch)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRoutingWith(t, stepRouting, map[string]string{
		"capabilities": `{"github-readonly":{},"post-merge-step":{"writes":true}}`,
	})
	want := `GORDON_ROUTING_CONFIG_FILE: capabilities: "post-merge-step" is built in: Gordon classifies it`
	if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err %v, want %q", err, want)
	}
}
