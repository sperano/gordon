package graph_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
)

// onboardRouting is testRouting with each project's repository and
// AgentConfigs, as a deployment's file has them.
func onboardRouting() profile.Config {
	c := testRouting()
	c.Projects[0].Repository, c.Projects[0].Workspace, c.Projects[0].AgentConfigs = "sperano/gordon", "gordon", []string{"go-service", "web"}
	c.Projects[1].Repository, c.Projects[1].Workspace, c.Projects[1].AgentConfigs = "sperano/Wiki", "wiki", []string{"homelab"}
	return c
}

// onboarding runs query with the new-project form on, its tasks created
// in wiki.
func onboarding(t *testing.T, s graph.Store, query string) answer {
	t.Helper()
	return runResolver(t, &graph.Resolver{Store: s, Routing: onboardRouting(), Owner: "eric", OnboardProject: "wiki"}, query)
}

func TestProjectSettingsPageNamesTheRepositoryAndWorkspace(t *testing.T) {
	wantData(t, onboarding(t, commandStore(), `{ projectSettings(project: "wiki") { repository workspace } }`),
		`{"projectSettings":{"repository":"sperano/Wiki","workspace":"wiki"}}`)
}

func TestNewProjectOptions(t *testing.T) {
	const fields = `{ newProjectOptions { project owner visibilities licenses agentConfigs parents } }`
	wantData(t, onboarding(t, commandStore(), fields), `{"newProjectOptions":{"project":"wiki","owner":"sperano",
		"visibilities":["private","public"],"licenses":["gpl-3.0","mit","apache-2.0","none"],
		"agentConfigs":["go-service","homelab","rust","swift","web"],"parents":["gordon","wiki"]}}`)
	// Without an onboarding project the form is off, and says so.
	a := run(t, commandStore(), `{ newProjectOptions { project owner } }`)
	wantData(t, a, `{"newProjectOptions":{"project":null,"owner":"sperano"}}`)
}

// TestOnboardProjectStoresACreateTask: the form's answers become a
// create-task in the onboarding project, in do mode, sent: its title
// names the repository and its description carries every answer.
func TestOnboardProjectStoresACreateTask(t *testing.T) {
	s := commandStore()
	wantData(t, onboarding(t, s, `mutation { onboardProject(key: "p1", project: {name: "courge", visibility: "private",
		license: "mit", description: "A squash", title: "Courge", parent: "gordon", agentConfigs: ["go-service", "web"],
		ciChecks: ["test"]}) { project command duplicate } }`),
		`{"onboardProject":{"project":"wiki","command":"create-task","duplicate":false}}`)
	if len(s.Commands) != 1 {
		t.Fatalf("commands %+v, want one", s.Commands)
	}
	c := s.Commands[0]
	description := c.NewTask.Description
	c.NewTask.Description = ""
	want := event.Command{Key: "web-p1", Name: event.CommandCreateTask, Project: "wiki",
		NewTask: &event.CommandNewTask{Title: "Onboard sperano/courge", Mode: "do", Send: true}}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("command %+v with task %+v, want %+v with %+v", c, *c.NewTask, want, *want.NewTask)
	}
	for _, line := range []string{"`scripts/onboard.py --declare-only --yes courge`", "- `--visibility`: `private`\n",
		"- `--license`: `mit`\n", "- `--description`: `A squash`\n", "- `--title`: `Courge`\n", "- `--parent`: `gordon`\n",
		"- `--agent-configs`: `go-service,web`\n", "- `--ci-check`, once for each of: `test`\n"} {
		if !strings.Contains(description, line) {
			t.Errorf("description lacks %q:\n%s", line, description)
		}
	}
}

// TestOnboardProjectTellsNullListsFromEmptyOnes: a list left out is the
// script's to decide, an empty one is none; start false saves the task
// for later.
func TestOnboardProjectTellsNullListsFromEmptyOnes(t *testing.T) {
	s := commandStore()
	onboarding(t, s, `mutation { onboardProject(key: "a", project: {name: "courge", existing: true}, start: false) { duplicate } }`)
	onboarding(t, s, `mutation { onboardProject(key: "b", project: {name: "courge", existing: true, agentConfigs: [], ciChecks: []}) { duplicate } }`)
	if len(s.Commands) != 2 {
		t.Fatalf("commands %+v, want two", s.Commands)
	}
	left, none := s.Commands[0].NewTask, s.Commands[1].NewTask
	if left.Send || !none.Send {
		t.Errorf("send %v and %v, want the first saved for later and the second started", left.Send, none.Send)
	}
	for _, want := range []string{"- `--agent-configs`: not given", "- `--ci-check`: not given", "which exists"} {
		if !strings.Contains(left.Description, want) {
			t.Errorf("description of lists left out lacks %q:\n%s", want, left.Description)
		}
	}
	for _, want := range []string{"- `--agent-configs`: `\"\"` (none)", "- `--no-ci-checks`"} {
		if !strings.Contains(none.Description, want) {
			t.Errorf("description of empty lists lacks %q:\n%s", want, none.Description)
		}
	}
}

func TestOnboardProjectRefusals(t *testing.T) {
	cases := map[string]struct{ project, want string }{
		"bad name": {`{name: "Courge", visibility: "private", license: "none"}`,
			"invalid new project: name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"already a project": {`{name: "gordon", existing: true}`,
			`invalid new project: name "gordon" is already onboarded (project gordon, repository sperano/gordon)`},
		"already a repository": {`{name: "wiki", existing: true}`,
			`invalid new project: name "wiki" is already onboarded (project wiki, repository sperano/Wiki)`},
		"no visibility": {`{name: "courge", license: "none"}`,
			`invalid new project: visibility "": a new repository takes one of [private public]`},
		"unknown license": {`{name: "courge", visibility: "public", license: "wtfpl"}`,
			`invalid new project: license "wtfpl": a new repository takes one of [gpl-3.0 mit apache-2.0 none]`},
		"unknown parent": {`{name: "courge", existing: true, parent: "nowhere"}`,
			`invalid new project: parent "nowhere" is not a configured project`},
		"a config that is no name": {`{name: "courge", existing: true, agentConfigs: ["a b"]}`,
			`invalid new project: agent_configs "a b" is not an AgentConfig name (a-z 0-9 -)`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := commandStore()
			wantError(t, onboarding(t, s, `mutation { onboardProject(key: "k", project: `+c.project+`) { project } }`), c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}

// TestOnboardProjectNeedsTheFormOnAndAGoodKey: no onboarding project,
// no task; and the key is createTask's.
func TestOnboardProjectNeedsTheFormOnAndAGoodKey(t *testing.T) {
	s := commandStore()
	const mutation = `mutation { onboardProject(key: "k", project: {name: "courge", existing: true}) { project } }`
	wantError(t, run(t, s, mutation), "the new-project form is off: the web mode names no onboarding project", `null`)
	wantError(t, onboarding(t, s, strings.Replace(mutation, `"k"`, `"a b"`, 1)),
		graph.ErrBadKey.Error(), `null`)
	if len(s.Commands) != 0 {
		t.Fatalf("commands %+v, want none", s.Commands)
	}
}

// TestOnboardProjectIsRefusedWhereTheTaskCannotBeCreated: the onboarding
// project's own defaults decide the task, as any createTask's.
func TestOnboardProjectIsRefusedWhereTheTaskCannotBeCreated(t *testing.T) {
	s := &graphtest.Store{}
	r := &graph.Resolver{Store: s, Routing: onboardRouting(), Owner: "eric", OnboardProject: "gone"}
	wantError(t, runResolver(t, r, `mutation { onboardProject(key: "k", project: {name: "courge", existing: true}) { project } }`),
		"no such project", `null`)
}
