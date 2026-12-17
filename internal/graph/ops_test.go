package graph_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// opsRouting is testRouting with the cluster and ansible targets
// covering gordon (in the configuration's target order, whatever the
// projects' order), and aws covering none.
func opsRouting() profile.Config {
	c := testRouting()
	c.Policy.AnsibleApplyProjects = []string{"gordon"}
	c.Policy.OpsProjects = []string{"wiki", "gordon"}
	return c
}

// TestNewTaskOptionsOpsTargets: a project an ops target covers offers
// OPS and its targets in the configuration's order; one none covers
// neither.
func TestNewTaskOptionsOpsTargets(t *testing.T) {
	c := opsRouting()
	c.Policy.OpsProjects = []string{"gordon"}
	r := &graph.Resolver{Store: settingsStore(), Routing: c}
	wantData(t, runResolver(t, r, `{ newTaskOptions { project modes opsTargets } }`), `{"newTaskOptions":[
		{"project":"gordon","modes":["ASK","DO","PLAN","OPS"],"opsTargets":["CLUSTER","ANSIBLE"]},
		{"project":"wiki","modes":["DO","PLAN"],"opsTargets":[]}]}`)
}

// TestCreateOpsTask: an OPS task with a target covering its project is
// stored with the target; one whose target does not cover it is refused
// and nothing stored.
func TestCreateOpsTask(t *testing.T) {
	s := settingsStore()
	r := &graph.Resolver{Store: s, Routing: opsRouting()}
	runResolver(t, r, `mutation { createTask(project: "gordon", key: "n", title: "T",
		fields: {mode: OPS, opsTarget: ANSIBLE, send: true}) { duplicate } }`)
	want := event.CommandNewTask{Title: "T", Mode: event.NewTaskOps, OpsTarget: "ansible", Send: true}
	if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, want) {
		t.Fatalf("commands %+v, want an ops ansible task", s.Commands)
	}
	s = settingsStore()
	r.Store = s
	wantError(t, runResolver(t, r, `mutation { createTask(project: "gordon", key: "n", title: "T",
		fields: {mode: OPS, opsTarget: AWS}) { project } }`), `bad command: ops target "aws" does not cover project gordon`, `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}

// TestSetModeStoresASetMode: setMode stores the web app's set-mode, OPS
// with its target or DO without one; any other mode, and a target the
// command refuses, store nothing.
func TestSetModeStoresASetMode(t *testing.T) {
	for _, c := range []struct {
		name, mutation string
		want           event.Command
	}{
		{"ops", `setMode(id: 1, key: "k", mode: OPS, opsTarget: AWS)`,
			event.Command{Name: event.CommandSetMode, Mode: "ops", OpsTarget: "aws"}},
		{"do", `setMode(id: 1, key: "k", mode: DO)`, event.Command{Name: event.CommandSetMode, Mode: "do"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { `+c.mutation+` { task command duplicate } }`),
				`{"setMode":{"task":"1","command":"set-mode","duplicate":false}}`)
			c.want.Key, c.want.Task = "web-k", 1001
			if !reflect.DeepEqual(s.Commands, []event.Command{c.want}) {
				t.Fatalf("commands %+v, want %+v", s.Commands, c.want)
			}
		})
	}
	for mutation, want := range map[string]string{
		`setMode(id: 1, key: "k", mode: PLAN)`:                   "bad command: mode PLAN: setMode takes one of [DO OPS]",
		`setMode(id: 1, key: "k", mode: AWS_APPLY)`:              "bad command: mode AWS_APPLY: setMode takes one of [DO OPS]",
		`setMode(id: 1, key: "k", mode: OPS)`:                    "bad command: mode ops needs an ops_target, one of [cluster aws ansible]",
		`setMode(id: 1, key: "k", mode: DO, opsTarget: CLUSTER)`: "bad command: only mode ops takes an ops_target",
	} {
		s := commandStore()
		wantError(t, run(t, s, `mutation { `+mutation+` { task } }`), want, `null`)
		if len(s.Commands) != 0 {
			t.Errorf("%s: commands %+v, want none", mutation, s.Commands)
		}
	}
}

// TestTaskOpsFields: a task shows its ops target (none for another
// mode) and the targets setMode takes for it: those covering its
// project, none for a project the configuration does not name.
func TestTaskOpsFields(t *testing.T) {
	for _, c := range []struct {
		project, mode, target, want string
	}{
		{"gordon", "ops", "cluster", `{"opsTarget":"CLUSTER","opsTargets":["CLUSTER","ANSIBLE"]}`},
		{"gordon", "do", "", `{"opsTarget":null,"opsTargets":["CLUSTER","ANSIBLE"]}`},
		{"wiki", "do", "", `{"opsTarget":null,"opsTargets":["CLUSTER"]}`},
		{"gone", "ops", "aws", `{"opsTarget":"AWS","opsTargets":[]}`},
	} {
		v := view(1, store.StatusBacklog, 0)
		v.Row.Project, v.Row.Mode, v.Row.OpsTarget = c.project, store.TaskMode(c.mode), c.target
		r := &graph.Resolver{Store: &graphtest.Store{Views: []store.TaskView{v}}, Routing: opsRouting()}
		wantData(t, runResolver(t, r, `{ task(id: 1) { opsTarget opsTargets } }`), `{"task":`+c.want+`}`)
	}
}
