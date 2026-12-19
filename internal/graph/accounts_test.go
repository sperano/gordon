package graph_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/limits"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// accountsRouting is testRouting with claude-code's two accounts, the
// secondary its default.
func accountsRouting() profile.Config {
	c := testRouting()
	r := c.Runners["claude-code"]
	r.Accounts = map[string]string{"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"}
	r.DefaultAccount = "secondary"
	c.Runners["claude-code"] = r
	return c
}

const accountChoicesJSON = `[{"name":"primary","default":false},{"name":"secondary","default":true}]`

// TestTaskAnswersItsAccount: a task answers its row's account, null for
// none, and the accounts setAccount takes: its agent's runner's, the
// project's default agent's without an agent, else the default
// variant's, none for a runner without accounts or a project the
// configuration does not name.
func TestTaskAnswersItsAccount(t *testing.T) {
	cases := []struct {
		name, project, agent, account, want string
		defaultAgent                        string
	}{
		{"agent's runner", "gordon", "claude-sonnet", "primary", `{"account":"primary","accountChoices":` + accountChoicesJSON + `}`, ""},
		{"no agent: the default variant's runner", "gordon", "", "", `{"account":null,"accountChoices":` + accountChoicesJSON + `}`, ""},
		{"runner without accounts", "gordon", "gpt-sol", "", `{"account":null,"accountChoices":[]}`, ""},
		{"unconfigured project", "gone", "claude-opus", "primary", `{"account":"primary","accountChoices":[]}`, ""},
		{"no agent: the project's default agent's runner", "gordon", "", "", `{"account":null,"accountChoices":[]}`, "gpt-sol"},
		{"no agent: a claude project default", "gordon", "", "", `{"account":null,"accountChoices":` + accountChoicesJSON + `}`, "claude-opus"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := view(1, store.StatusBacklog, 0)
			v.Row.Project, v.Row.Agent, v.Row.Account = c.project, c.agent, c.account
			s := &graphtest.Store{Views: []store.TaskView{v}}
			if c.defaultAgent != "" {
				s.Settings = map[string]store.ProjectSettings{"gordon": {Project: "gordon", DefaultAgent: c.defaultAgent}}
			}
			r := &graph.Resolver{Store: s, Routing: accountsRouting()}
			wantData(t, runResolver(t, r, `{ task(id: 1) { account accountChoices { name default } } }`), `{"task":`+c.want+`}`)
		})
	}
}

// TestTaskReportsAProjectSettingsFailure: an agent-less task's account
// choices read its project's settings; a failed read fails the query
// with the store's error rather than answering the default variant's.
func TestTaskReportsAProjectSettingsFailure(t *testing.T) {
	v := view(1, store.StatusBacklog, 0)
	v.Row.Project, v.Row.Agent = "gordon", ""
	s := &graphtest.Store{Views: []store.TaskView{v}, Fail: map[string]error{"ProjectSettings": errors.New("down")}}
	r := &graph.Resolver{Store: s, Routing: accountsRouting()}
	a := runResolver(t, r, `{ task(id: 1) { accountChoices { name } } }`)
	if want := []string{"down"}; !reflect.DeepEqual(a.messages(), want) || string(a.Data) != `{"task":null}` {
		t.Fatalf("answer %+v, want the store's error and no task", a)
	}
}

// TestNewTaskAgentsListTheirAccounts: each agent lists its runner's
// accounts, none for a runner without.
func TestNewTaskAgentsListTheirAccounts(t *testing.T) {
	r := &graph.Resolver{Store: settingsStore(), Routing: accountsRouting()}
	a := runResolver(t, r, `{ newTaskOptions { agents { name accounts { name default } } } }`)
	var got struct {
		NewTaskOptions []struct {
			Agents []struct {
				Name     string
				Accounts []graph.AccountChoice
			}
		}
	}
	decode(t, a, &got)
	want := []graph.AccountChoice{{Name: "primary"}, {Name: "secondary", Default: true}}
	claude := 0
	for _, agent := range got.NewTaskOptions[0].Agents {
		runner, _ := accountsRouting().RunnerOf(agent.Name)
		switch {
		case runner.Type == "claude-code" && !reflect.DeepEqual(agent.Accounts, want):
			t.Errorf("%s: accounts %+v, want %+v", agent.Name, agent.Accounts, want)
		case runner.Type != "claude-code" && len(agent.Accounts) != 0:
			t.Errorf("%s: accounts %+v, want none", agent.Name, agent.Accounts)
		case runner.Type == "claude-code":
			claude++
		}
	}
	if claude == 0 || claude == len(got.NewTaskOptions[0].Agents) {
		t.Errorf("%d claude-code agents of %d, want some and not all", claude, len(got.NewTaskOptions[0].Agents))
	}
}

// TestCreateTaskStoresItsAccount: a new task's account its agent's runner
// lists is sent with the create-task; one it does not list is refused,
// nothing stored.
func TestCreateTaskStoresItsAccount(t *testing.T) {
	s := settingsStore()
	r := &graph.Resolver{Store: s, Routing: accountsRouting()}
	runResolver(t, r, `mutation { createTask(project: "gordon", key: "k", title: "T",
		fields: {agent: "claude-opus", account: "primary"}) { project } }`)
	if len(s.Commands) != 1 || s.Commands[0].NewTask == nil || s.Commands[0].NewTask.Account != "primary" {
		t.Fatalf("commands %+v, want a create-task of account primary", s.Commands)
	}
	s = settingsStore()
	r = &graph.Resolver{Store: s, Routing: accountsRouting()}
	wantError(t, runResolver(t, r, `mutation { createTask(project: "gordon", key: "k", title: "T",
		fields: {agent: "claude-opus", account: "tertiary"}) { project } }`),
		`bad command: agent claude-opus's runner has no account "tertiary"`, `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}

// TestRunsAnswerTheirAccount: a run answers the account it ran on, null
// for none.
func TestRunsAnswerTheirAccount(t *testing.T) {
	s := commandStore()
	s.Runs = map[int64][]store.RunView{1001: {
		{Name: "grdn-1-gordon-impl-opus", Family: "task-implement", Account: "primary"},
		{Name: "grdn-1-gordon-impl-sol", Family: "task-implement"}}}
	wantData(t, run(t, s, `{ task(id: 1) { runs { name account } } }`),
		`{"task":{"runs":[{"name":"grdn-1-gordon-impl-opus","account":"primary"},{"name":"grdn-1-gordon-impl-sol","account":null}]}}`)
}

// TestAccountLimitsNameTheAccounts: a runner's accounts answer their name
// and the default; a runner without accounts answers none.
func TestAccountLimitsNameTheAccounts(t *testing.T) {
	r := limitsResolver(&graphtest.Store{})
	r.Routing = accountsRouting()
	wantData(t, runResolver(t, r, `{ accountLimits { credential account default } }`), `{"accountLimits":[
		{"credential":"claude-oauth-primary","account":"primary","default":false},
		{"credential":"claude-oauth-secondary","account":"secondary","default":true},
		{"credential":"codex-oauth","account":null,"default":false}]}`)
	got := graph.AccountLimitOf(limits.Status{Account: limits.Account{Credential: "c", Runner: "claude-code",
		Name: "primary", Default: true}, State: limits.Clear})
	if got.Account == nil || *got.Account != "primary" || !got.Default {
		t.Errorf("AccountLimitOf = %+v, want account primary, default", got)
	}
}
