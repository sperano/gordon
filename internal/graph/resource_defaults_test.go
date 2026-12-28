package graph_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// defaultsChoices are the configured choices of the resource defaults
// tests, the deployment's defaults cores:2 and memory:4.
func defaultsChoices() graph.Choices {
	return graph.Choices{Cores: map[string]int{"cores:2": 2, "cores:8": 8},
		Memory: map[string]string{"memory:4": "4Gi", "memory:16": "16Gi"}, DefaultCores: "cores:2", DefaultMemory: "memory:4"}
}

// marked are a newTaskOptions entry's cores and memory choices with the
// named ones marked default.
func marked(cores, memory string) string {
	return `{"cores":[{"name":"cores:2","default":` + is(cores == "cores:2") + `},{"name":"cores:8","default":` +
		is(cores == "cores:8") + `}],"memory":[{"name":"memory:4","default":` + is(memory == "memory:4") +
		`},{"name":"memory:16","default":` + is(memory == "memory:16") + `}]}`
}

func is(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// TestSettingsDefaultsMarkTheChoices: a project's cores and memory
// default is its setting, else the global one, else the deployment's; a
// setting naming a choice the configuration no longer lists is skipped
// for the next of them, as dispatch skips it. Both newTaskOptions and a task mark it.
func TestSettingsDefaultsMarkTheChoices(t *testing.T) {
	cases := map[string]struct {
		project, global store.ResourceDefaults
		cores, memory   string
	}{
		"deployment's": {cores: "cores:2", memory: "memory:4"},
		"global":       {global: store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}, cores: "cores:8", memory: "memory:16"},
		"project's over the global": {project: store.ResourceDefaults{Cores: "cores:2"},
			global: store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}, cores: "cores:2", memory: "memory:16"},
		"project's memory over the global": {project: store.ResourceDefaults{Memory: "memory:4"},
			global: store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}, cores: "cores:8", memory: "memory:4"},
		"unlisted project's skipped for the global": {project: store.ResourceDefaults{Cores: "cores:99", Memory: "memory:99"},
			global: store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}, cores: "cores:8", memory: "memory:16"},
		"unlisted skipped": {project: store.ResourceDefaults{Cores: "cores:99"},
			global: store.ResourceDefaults{Memory: "memory:99"}, cores: "cores:2", memory: "memory:4"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := settingsStore()
			gordon := s.Settings["gordon"]
			gordon.Resources = &c.project
			s.Settings["gordon"] = gordon
			s.GlobalSettingsRow = &store.GlobalSettings{Resources: &c.global}
			s.Views = []store.TaskView{view(1, store.StatusBacklog, 0)}
			r := &graph.Resolver{Store: s, Routing: testRouting(), Choices: defaultsChoices()}
			// wiki has no settings row: the global default, else the deployment's.
			wiki := marked(chosen(c.global.Cores, "cores:8", "cores:2"), chosen(c.global.Memory, "memory:16", "memory:4"))
			wantData(t, runResolver(t, r, `{ newTaskOptions { cores { name default } memory { name default } } }`),
				`{"newTaskOptions":[`+marked(c.cores, c.memory)+`,`+wiki+`]}`)
			wantData(t, runResolver(t, r, `{ task(id: 1) { coreChoices { name default } memoryChoices { name default } } }`),
				strings.NewReplacer(`"cores":`, `"coreChoices":`, `"memory":`, `"memoryChoices":`).Replace(
					`{"task":`+marked(c.cores, c.memory)+`}`))
		})
	}
}

// chosen is listed when setting names it, else fallback.
func chosen(setting, listed, fallback string) string {
	if setting == listed {
		return listed
	}
	return fallback
}

// TestResourceDefaultsReadFailure: a failed read of the defaults fails
// the task and newTaskOptions rather than marking the deployment's.
func TestResourceDefaultsReadFailure(t *testing.T) {
	s := settingsStore()
	s.Views = []store.TaskView{view(1, store.StatusBacklog, 0)}
	s.Fail = map[string]error{"ResourceDefaults": errors.New("down")}
	r := &graph.Resolver{Store: s, Routing: testRouting(), Choices: defaultsChoices()}
	wantError(t, runResolver(t, r, `{ task(id: 1) { id } }`), "down", `{"task":null}`)
	wantError(t, runResolver(t, r, `{ newTaskOptions { project } }`), "down", `null`)
}

// TestUpdateProjectSettingsResourceDefaults: an edit sets the project's
// defaults, null clearing one; an edit without them keeps the stored
// ones; a name none of the choices lists is refused, nothing stored.
func TestUpdateProjectSettingsResourceDefaults(t *testing.T) {
	s := editStore()
	r := &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric", Choices: defaultsChoices()}
	edit := func(defaults string) answer {
		return runResolver(t, r, strings.TrimSuffix(editGordon, "}")+defaults+`}) { resourceDefaults { cores memory } } }`)
	}
	wantData(t, edit(`, resourceDefaults: {cores: "cores:8", memory: "memory:16"}`),
		`{"updateProjectSettings":{"resourceDefaults":{"cores":"cores:8","memory":"memory:16"}}}`)
	wantData(t, edit(``), `{"updateProjectSettings":{"resourceDefaults":{"cores":"cores:8","memory":"memory:16"}}}`)
	wantData(t, edit(`, resourceDefaults: {cores: null, memory: "memory:4"}`),
		`{"updateProjectSettings":{"resourceDefaults":{"cores":null,"memory":"memory:4"}}}`)
	stored := &store.ResourceDefaults{Memory: "memory:4"}
	for defaults, msg := range map[string]string{
		`{cores: "cores:99"}`:   `default cores "cores:99": not a configured choice`,
		`{memory: "memory:99"}`: `default memory "memory:99": not a configured choice`,
	} {
		wantError(t, edit(`, resourceDefaults: `+defaults), msg, `null`)
		if got := s.Settings["gordon"].Resources; !reflect.DeepEqual(got, stored) {
			t.Fatalf("a refused edit stored %+v, want %+v", got, stored)
		}
	}
	wantData(t, runResolver(t, r, `{ projectSettings(project: "gordon") { settings { resourceDefaults { cores memory } } } }`),
		`{"projectSettings":{"settings":{"resourceDefaults":{"cores":null,"memory":"memory:4"}}}}`)
}

// TestGlobalSettingsResourceDefaults: the global settings answer their
// defaults and the choices they may name, the deployment's defaults
// marked; an edit sets them, keeps them when it omits them, and refuses
// a name none of the choices lists.
func TestGlobalSettingsResourceDefaults(t *testing.T) {
	s := editStore()
	r := &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric", Choices: defaultsChoices()}
	wantData(t, runResolver(t, r, `{ globalSettings { resourceDefaults { cores memory } coreChoices { name default }
		memoryChoices { name default } } }`),
		`{"globalSettings":{"resourceDefaults":{"cores":null,"memory":null},`+
			strings.NewReplacer(`"cores":`, `"coreChoices":`, `"memory":`, `"memoryChoices":`).Replace(
				strings.TrimPrefix(marked("cores:2", "memory:4"), "{"))+`}`)
	const fields = `{ resourceDefaults { cores memory } } }`
	wantData(t, runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		resourceDefaults: {cores: "cores:8", memory: "memory:16"}}) `+fields),
		`{"updateGlobalSettings":{"resourceDefaults":{"cores":"cores:8","memory":"memory:16"}}}`)
	wantData(t, runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: false}) `+fields),
		`{"updateGlobalSettings":{"resourceDefaults":{"cores":"cores:8","memory":"memory:16"}}}`)
	wantError(t, runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: true,
		resourceDefaults: {memory: "memory:99"}}) `+fields), `default memory "memory:99": not a configured choice`, `null`)
	want := store.GlobalSettings{AutoMerge: false, Resources: &store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"},
		Accounts: route.AccountSettings{}, Agents: &store.AgentDefaults{}, UpdatedAt: settingsWritten, UpdatedBy: "eric"}
	if !reflect.DeepEqual(*s.GlobalSettingsRow, want) {
		t.Fatalf("stored %+v, want %+v", *s.GlobalSettingsRow, want)
	}
	wantData(t, runResolver(t, r, `mutation { updateGlobalSettings(settings: {autoMerge: false,
		resourceDefaults: {cores: null, memory: null}}) `+fields),
		`{"updateGlobalSettings":{"resourceDefaults":{"cores":null,"memory":null}}}`)
}
