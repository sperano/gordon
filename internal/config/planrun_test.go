package config

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// planWorker is a worker with a project that runs its plans in their
// own Kelos Task, and the given families' prompts.
func planWorker(prompts map[run.Family]string) Worker {
	w := wakeWorker(prompts)
	w.Routing.Projects = []profile.Project{{Name: "gordon",
		AskSession: &profile.AskSession{Name: "ask-gordon"},
		Profiles:   map[profile.Mode]string{profile.ModePlan: "plan-readonly"}}}
	return w
}

func TestCheckPlanRuns(t *testing.T) {
	missing := "GORDON_DISPATCH_CONFIG_FILE: the routing file's plan profiles need a task-plan template"
	unquoted := "GORDON_DISPATCH_CONFIG_FILE: the task-plan template's prompt must quote {{.plan}}"
	prompt := func(p string) map[run.Family]string { return map[run.Family]string{run.TaskPlan: p} }
	cases := map[string]struct {
		w    Worker
		want string
	}{
		"quoted":          {planWorker(prompt("Request:\n{{.plan}}")), ""},
		"quoted, spaced":  {planWorker(prompt("{{ .plan }}")), ""},
		"no template":     {planWorker(nil), missing},
		"only plan_id":    {planWorker(prompt("{{.plan_id}}")), unquoted},
		"a field path":    {planWorker(prompt("{{.plan.text}}")), unquoted},
		"not quoted":      {planWorker(prompt("no data")), unquoted},
		"no plan profile": {wakeWorker(nil), ""},
		"no Kelos config": {Worker{Routing: planWorker(nil).Routing}, ""},
	}
	for name, c := range cases {
		var r reader
		r.checkPlanRuns(c.w)
		err := r.err()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v, want accepted", name, err)
		case c.want != "" && (err == nil || err.Error() != c.want):
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

// TestWorkerRefusesAWritingPlanProfile: the routing file's validation
// refuses a plan profile that writes.
func TestWorkerRefusesAWritingPlanProfile(t *testing.T) {
	env := workerEnv(t)
	overlay := `{"policy":{"pr_readiness":true},"renovate_major_tasks":[],"projects":[{"profiles":{"plan":"default"},` +
		`"ask_session":{"name":"ask-hollingsworth","variant":"claude-opus","turn_timeout_seconds":600}}]}`
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, overlay)
	_, err := LoadWorker(envOf(env))
	want := `GORDON_ROUTING_CONFIG_FILE: projects: hollingsworth: ` + profile.CodeReadOnlyViolation +
		`: plan needs a read-only profile, "default" writes`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err %v, want %q", err, want)
	}
}
