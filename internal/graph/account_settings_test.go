package graph_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// accountsNow is 2027-01-15 23:30 in Los Angeles, already the 16th in
// UTC.
var accountsNow = time.Date(2027, 1, 16, 7, 30, 0, 0, time.UTC)

// withAccounts is s with the global settings' accounts a.
func withAccounts(s *graphtest.Store, a route.AccountSettings) *graphtest.Store {
	s.GlobalSettingsRow = &store.GlobalSettings{AutoMerge: true, Accounts: a}
	return s
}

// accountsResolver is a resolver of s under accountsRouting at
// accountsNow, as the owner.
func accountsResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: accountsRouting(), Owner: "eric", Now: func() time.Time { return accountsNow }}
}

// TestAccountChoicesLeaveOutTheAccountsOff: a task's accountChoices and
// each agent's accounts leave out an account turned off, or past its last
// day in Los Angeles; one on its last day stays.
func TestAccountChoicesLeaveOutTheAccountsOff(t *testing.T) {
	both := []graph.AccountChoice{{Name: "primary"}, {Name: "secondary", Default: true}}
	secondaryAlone := []graph.AccountChoice{{Name: "secondary", Default: true}}
	for name, tc := range map[string]struct {
		setting route.AccountSetting
		want    string
		agent   []graph.AccountChoice
	}{
		"off":          {route.AccountSetting{}, `[{"name":"secondary","default":true}]`, secondaryAlone},
		"past its day": {route.AccountSetting{Enabled: true, EnabledUntil: "2027-01-14"}, `[{"name":"secondary","default":true}]`, secondaryAlone},
		"on its day":   {route.AccountSetting{Enabled: true, EnabledUntil: "2027-01-15"}, accountChoicesJSON, both},
		"on, no end":   {route.AccountSetting{Enabled: true}, accountChoicesJSON, both},
	} {
		t.Run(name, func(t *testing.T) {
			v := view(1, store.StatusBacklog, 0)
			v.Row.Project, v.Row.Agent = "gordon", "claude-opus"
			s := withAccounts(settingsStore(), route.AccountSettings{"primary": tc.setting})
			s.Views = []store.TaskView{v}
			r := accountsResolver(s)
			wantData(t, runResolver(t, r, `{ task(id: 1) { accountChoices { name default } } }`),
				`{"task":{"accountChoices":`+tc.want+`}}`)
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
			found := false
			for _, agent := range got.NewTaskOptions[0].Agents {
				if agent.Name != "claude-opus" {
					continue
				}
				found = true
				if !reflect.DeepEqual(agent.Accounts, tc.agent) {
					t.Errorf("claude-opus accounts %+v, want %+v", agent.Accounts, tc.agent)
				}
			}
			if !found {
				t.Error("no claude-opus agent")
			}
		})
	}
}

// TestProjectSettingsAgentsLeaveOutTheAccountsOff: the project settings
// page's agents leave out an account off too.
func TestProjectSettingsAgentsLeaveOutTheAccountsOff(t *testing.T) {
	s := withAccounts(editStore(), route.AccountSettings{"primary": {}})
	a := runResolver(t, accountsResolver(s), `{ projectSettings(project: "gordon") { agents { name accounts { name } } } }`)
	var got struct {
		ProjectSettings struct {
			Agents []struct {
				Name     string
				Accounts []graph.AccountChoice
			}
		}
	}
	decode(t, a, &got)
	found := false
	for _, agent := range got.ProjectSettings.Agents {
		if agent.Name == "claude-opus" {
			found = true
			if !reflect.DeepEqual(agent.Accounts, []graph.AccountChoice{{Name: "secondary"}}) {
				t.Errorf("claude-opus accounts %+v, want secondary alone", agent.Accounts)
			}
		}
	}
	if !found {
		t.Error("no claude-opus agent")
	}
}

// TestAccountChoicesReportASettingsFailure: a failed global settings
// read fails the query rather than offering every account.
func TestAccountChoicesReportASettingsFailure(t *testing.T) {
	v := view(1, store.StatusBacklog, 0)
	v.Row.Project, v.Row.Agent = "gordon", "claude-opus"
	s := &graphtest.Store{Views: []store.TaskView{v}, Fail: map[string]error{"GlobalSettings": errors.New("down")}}
	a := runResolver(t, accountsResolver(s), `{ task(id: 1) { accountChoices { name } } }`)
	if want := []string{"down"}; !reflect.DeepEqual(a.messages(), want) || string(a.Data) != `{"task":null}` {
		t.Fatalf("answer %+v, want the store's error and no task", a)
	}
}

// TestAccountLimitsLeaveOutTheAccountsOff: the header's limits leave out
// an account off, but keep a runner's one credential.
func TestAccountLimitsLeaveOutTheAccountsOff(t *testing.T) {
	r := accountsResolver(withAccounts(&graphtest.Store{}, route.AccountSettings{"primary": {}}))
	wantData(t, runResolver(t, r, `{ accountLimits { credential account } }`), `{"accountLimits":[
		{"credential":"claude-oauth-secondary","account":"secondary"},
		{"credential":"codex-oauth","account":null}]}`)
}

// TestAccountsKeepADefaultStoredOff: a runner's default account the
// stored settings name off (a routing change made it the default after
// the edit) stays in its choices and limits, since its runs take it.
func TestAccountsKeepADefaultStoredOff(t *testing.T) {
	v := view(1, store.StatusBacklog, 0)
	v.Row.Project, v.Row.Agent = "gordon", "claude-opus"
	s := withAccounts(settingsStore(), route.AccountSettings{"secondary": {}})
	s.Views = []store.TaskView{v}
	r := accountsResolver(s)
	wantData(t, runResolver(t, r, `{ task(id: 1) { accountChoices { name default } } }`),
		`{"task":{"accountChoices":`+accountChoicesJSON+`}}`)
	wantData(t, runResolver(t, r, `{ accountLimits { credential account } }`), `{"accountLimits":[
		{"credential":"claude-oauth-primary","account":"primary"},
		{"credential":"claude-oauth-secondary","account":"secondary"},
		{"credential":"codex-oauth","account":null}]}`)
}

// TestAccountLimitsReportASettingsFailure: a failed global settings read
// fails the header's limits rather than listing every account.
func TestAccountLimitsReportASettingsFailure(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"GlobalSettings": errors.New("down")}}
	wantError(t, runResolver(t, accountsResolver(s), `{ accountLimits { account } }`), "down", "null")
}

// TestCreateTaskReportsASettingsFailure: a failed global settings read
// fails a new task before its command is stored, rather than creating
// it with every account offered.
func TestCreateTaskReportsASettingsFailure(t *testing.T) {
	s := settingsStore()
	s.Fail = map[string]error{"GlobalSettings": errors.New("down")}
	wantError(t, runResolver(t, accountsResolver(s), `mutation { createTask(project: "gordon", key: "k", title: "T",
		fields: {agent: "claude-opus"}) { project } }`), "down", `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}

// TestGlobalSettingsAnswerTheAccounts: every account a runner lists, by
// name, with its setting (on, no end, without one), whether it is a
// default and whether it is offered at the resolver's clock.
func TestGlobalSettingsAnswerTheAccounts(t *testing.T) {
	s := withAccounts(editStore(), route.AccountSettings{"primary": {Enabled: true, EnabledUntil: "2027-01-14"},
		"gone": {}})
	wantData(t, runResolver(t, accountsResolver(s), `{ globalSettings { accounts { name enabled enabledUntil default offered } } }`),
		`{"globalSettings":{"accounts":[
		{"name":"primary","enabled":true,"enabledUntil":"2027-01-14","default":false,"offered":false},
		{"name":"secondary","enabled":true,"enabledUntil":null,"default":true,"offered":true}]}}`)
}

// TestUpdateGlobalSettingsAccounts: an edit's accounts replace the
// stored ones; an edit without them keeps them.
func TestUpdateGlobalSettingsAccounts(t *testing.T) {
	s := withAccounts(editStore(), route.AccountSettings{"primary": {}})
	r := accountsResolver(s)
	wantData(t, runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		accounts: [{name: "primary", enabled: true, enabledUntil: "2027-01-31"}]}) { accounts { name enabled enabledUntil } } }`),
		`{"updateGlobalSettings":{"accounts":[{"name":"primary","enabled":true,"enabledUntil":"2027-01-31"},
		{"name":"secondary","enabled":true,"enabledUntil":null}]}}`)
	want := route.AccountSettings{"primary": {Enabled: true, EnabledUntil: "2027-01-31"}}
	if !reflect.DeepEqual(s.GlobalSettingsRow.Accounts, want) {
		t.Fatalf("stored %+v, want %+v", s.GlobalSettingsRow.Accounts, want)
	}
	runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: false}) { autoMerge } }`)
	if !reflect.DeepEqual(s.GlobalSettingsRow.Accounts, want) {
		t.Fatalf("an edit without accounts stored %+v, want %+v kept", s.GlobalSettingsRow.Accounts, want)
	}
	runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: false, accounts: null}) { autoMerge } }`)
	if !reflect.DeepEqual(s.GlobalSettingsRow.Accounts, want) {
		t.Fatalf("an edit of null accounts stored %+v, want %+v kept", s.GlobalSettingsRow.Accounts, want)
	}
	runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: false, accounts: []}) { autoMerge } }`)
	if none := (route.AccountSettings{}); !reflect.DeepEqual(s.GlobalSettingsRow.Accounts, none) {
		t.Fatalf("an edit of no accounts stored %+v, want %+v", s.GlobalSettingsRow.Accounts, none)
	}
}

// TestUpdateGlobalSettingsAccountRefusals: an account named twice, one
// no runner lists and the default turned off are refused with their
// message, nothing stored.
func TestUpdateGlobalSettingsAccountRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ accounts, want string }{
		"twice": {`[{name: "primary", enabled: false}, {name: "primary", enabled: true}]`,
			`account "primary": account named twice`},
		"unknown": {`[{name: "tertiary", enabled: false}]`,
			`invalid account settings: account "tertiary": no runner lists it`},
		"default off": {`[{name: "secondary", enabled: false}]`,
			`invalid account settings: account "secondary": runner claude-code's default_account cannot be turned off`},
	} {
		t.Run(name, func(t *testing.T) {
			s := withAccounts(editStore(), route.AccountSettings{})
			wantError(t, runResolver(t, accountsResolver(s), `mutation { updateGlobalSettings(settings: {autoMerge: true,
				accounts: `+tc.accounts+`}) { autoMerge } }`), tc.want, `null`)
			if len(s.GlobalSettingsRow.Accounts) != 0 || s.GlobalSettingsRow.UpdatedBy != "" {
				t.Errorf("a refused edit was stored: %+v", s.GlobalSettingsRow)
			}
		})
	}
}

// TestCreateTaskRefusesAnAccountOff: a new task naming an account off is
// refused before its command is stored.
func TestCreateTaskRefusesAnAccountOff(t *testing.T) {
	s := withAccounts(settingsStore(), route.AccountSettings{"primary": {}})
	wantError(t, runResolver(t, accountsResolver(s), `mutation { createTask(project: "gordon", key: "k", title: "T",
		fields: {agent: "claude-opus", account: "primary"}) { project } }`),
		`bad command: account "primary" is turned off in the settings`, `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}
